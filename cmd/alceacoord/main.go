package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"alceacore.ru/alceamesh/internal/audit"
	"alceacore.ru/alceamesh/internal/coordinator"
	"alceacore.ru/alceamesh/internal/coordinator/api"
	"alceacore.ru/alceamesh/internal/coordinator/sqlitestore"
	"alceacore.ru/alceamesh/internal/identity"
	buildversion "alceacore.ru/alceamesh/internal/version"
	"alceacore.ru/alceamesh/internal/wgpeers"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("no command given")
	}
	command, rest := args[0], args[1:]
	switch command {
	case "version", "-v", "--version":
		fmt.Printf("alceacoord %s\n", buildversion.String())
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	case "run":
		return cmdRun(rest)
	case "token":
		return cmdToken(rest)
	default:
		usage()
		return fmt.Errorf("unknown command %q", command)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `alceacoord - AlceaMesh coordinator (control plane for the VPS)

usage:
  alceacoord run   [--listen ADDR] [--db FILE] [--admin-key KEY] [--pool CIDR] [--presence-ttl DUR]
  alceacoord token [--db FILE] [--label TEXT] [--mesh-ip IP] [--ttl-hours N]
  alceacoord version

The coordinator keeps the device registry, hands out mesh IPs through enrollment
tokens and tracks presence. It never stores files. Run it on the VPS and expose
it to the mesh (a TLS reverse proxy in front is recommended).

The admin key defaults to the ALCEAMESH_ADMIN_KEY environment variable.
`)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	listen := fs.String("listen", ":7788", "address to listen on")
	dbPath := fs.String("db", "alceacoord.db", "SQLite database file")
	adminKey := fs.String("admin-key", os.Getenv("ALCEAMESH_ADMIN_KEY"), "admin API key (env ALCEAMESH_ADMIN_KEY)")
	pool := fs.String("pool", coordinator.DefaultPool, "mesh IP pool (CIDR)")
	presenceTTL := fs.Duration("presence-ttl", coordinator.DefaultPresenceTTL, "presence timeout")
	legacyMode := fs.Bool("legacy-mode", true, "accept requests without a device signature (for clients older than the trust update)")
	tlsCert := fs.String("tls-cert", "", "TLS certificate (enables HTTPS, together with -tls-key)")
	tlsKey := fs.String("tls-key", "", "TLS private key")
	publicListen := fs.String("public-listen", "", "additional address for the public listener (registration, version, ping only)")
	publicHTTP := fs.Bool("public-http", false, "serve the public listener over plain HTTP (use when a TLS proxy such as Caddy is in front)")
	panelListen := fs.String("panel-listen", "", "address for the plain-HTTP admin panel (inside the mesh only, e.g. 10.66.66.1:8081)")
	wgInterface := fs.String("wg-interface", "", "WireGuard interface to manage peers on (empty = off, e.g. wg1)")
	wgPort := fs.Int("wg-port", 0, "WireGuard listen port to enforce on that interface (0 = leave as it is)")
	wgSync := fs.Duration("wg-sync", 60*time.Second, "how often to reconcile WireGuard peers (0 = only when devices change)")
	wgDryRun := fs.Bool("wg-dry-run", false, "log the peer changes without applying them")
	wgEndpoint := fs.String("wg-endpoint", "", "public host:port of this WireGuard interface, given to clients on join (e.g. vps.example:52829)")
	wgMTU := fs.Int("wg-mtu", 1420, "MTU for the configs handed to clients")
	networkName := fs.String("network-name", "Alcea Private Network", "network name shown to clients and in the admin panel")
	clientAllowed := fs.String("client-allowed-ips", "", "routes handed to clients, comma separated (empty = the pool only; use 0.0.0.0/0,::/0 for a full tunnel)")
	clientDNS := fs.String("client-dns", "", "DNS servers handed to clients, comma separated (empty = none)")
	publicURL := fs.String("public-url", "https://mesh.alceacore.ru", "address used to build invitation links handed to the owner")
	enrollRate := fs.Int("enroll-rate", 10, "registration attempts per minute per address (0 = unlimited)")
	enrollBurst := fs.Int("enroll-burst", 5, "how many registration attempts may happen back to back")
	auditLog := fs.String("audit-log", "", "file for security audit events (default: the service log)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := sqlitestore.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open store %s: %w", *dbPath, err)
	}
	defer store.Close()

	registry, err := coordinator.NewRegistry(store, coordinator.Options{
		Pool:        *pool,
		PresenceTTL: *presenceTTL,
	})
	if err != nil {
		return err
	}

	server := &api.Server{
		Registry:         registry,
		AdminKey:         *adminKey,
		Version:          buildversion.String(),
		Pool:             *pool,
		NetworkName:      strings.TrimSpace(*networkName),
		PublicURL:        strings.TrimRight(strings.TrimSpace(*publicURL), "/"),
		RequireSignature: !*legacyMode,
		Nonces:           identity.NewNonceCache(identity.DefaultNonceTTL, identity.DefaultNonceLimit),
		Limiter:          api.NewLimiter(*enrollRate, *enrollBurst, 0),
		Audit:            audit.NewStdLogger(),
		StartedAt:        time.Now(),
	}
	if *auditLog != "" {
		logger, closer, err := audit.NewFile(*auditLog)
		if err != nil {
			return err
		}
		defer closer.Close()
		server.Audit = logger
	}
	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	var publicServer *http.Server
	var panelServer *http.Server

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		log.Println("shutting down")
		_ = httpServer.Close()
		if publicServer != nil {
			_ = publicServer.Close()
		}
		if panelServer != nil {
			_ = panelServer.Close()
		}
	}()

	if *adminKey == "" {
		log.Println("warning: no admin key set, token management is disabled")
	}
	if *legacyMode {
		log.Println("warning: legacy mode is on — requests without a device signature are accepted (fits clients older than the trust update; turn off with -legacy-mode=false)")
	}
	if (*tlsCert == "") != (*tlsKey == "") {
		return fmt.Errorf("tls-cert and tls-key must be set together")
	}

	if *publicListen != "" {
		publicServer = &http.Server{
			Addr:              *publicListen,
			Handler:           server.PublicHandler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			var err error
			if *tlsCert != "" && !*publicHTTP {
				err = publicServer.ListenAndServeTLS(*tlsCert, *tlsKey)
			} else {
				err = publicServer.ListenAndServe()
			}
			if err != nil && err != http.ErrServerClosed {
				log.Printf("public listener stopped: %v", err)
			}
		}()
		scheme := "https"
		if *publicHTTP {
			scheme = "http (за TLS-прокси)"
		}
		log.Printf("alceacoord public listener on %s — %s, отдаёт регистрацию, версию и ping", *publicListen, scheme)
	}

	scheme := "http"
	if *tlsCert != "" {
		scheme = "https"
	}
	log.Printf("alceacoord %s listening on %s (%s, db=%s, pool=%s, presence-ttl=%s)",
		buildversion.String(), *listen, scheme, *dbPath, *pool, *presenceTTL)

	if *panelListen != "" {
		panelServer = &http.Server{
			Addr:              *panelListen,
			Handler:           server.PanelHandler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			log.Printf("alceacoord admin panel on %s — http, отдаёт страницу управления (только из сети, браузер владельца)", *panelListen)
			if err := panelServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Printf("panel listener stopped: %v", err)
			}
		}()
	}

	if *wgInterface != "" {
		manager, err := wgpeers.NewWgCtrl(*wgInterface, *wgPort)
		if err != nil {
			return err
		}
		defer manager.Close()

		publicKey, err := manager.PublicKey()
		if err != nil {
			return err
		}
		server.WireGuardServerPublicKey = publicKey
		server.WireGuardEndpoint = strings.TrimSpace(*wgEndpoint)
		server.WireGuardMTU = *wgMTU
		server.WireGuardAllowedIPs = []string{strings.TrimSpace(*pool)}
		if custom := splitList(*clientAllowed); len(custom) > 0 {
			server.WireGuardAllowedIPs = custom
		}
		server.WireGuardDNS = splitList(*clientDNS)
		for _, route := range server.WireGuardAllowedIPs {
			if route == "0.0.0.0/0" || route == "::/0" {
				log.Println("warning: -client-allowed-ips sends all traffic through the tunnel — the hub needs NAT and forwarding (см. docs/coordinator.md §11)")
			}
		}
		server.WireGuardInterface = strings.TrimSpace(*wgInterface)
		server.Interfaces = func() ([]api.InterfaceInfo, error) {
			list, err := wgpeers.ListInterfaces()
			if err != nil {
				return nil, err
			}
			out := make([]api.InterfaceInfo, 0, len(list))
			for _, item := range list {
				out = append(out, api.InterfaceInfo{Name: item.Name, PeerCount: len(item.Peers), Keys: item.Peers})
			}
			return out, nil
		}
		if server.WireGuardEndpoint == "" {
			log.Println("warning: -wg-endpoint is not set — clients will not get a ready configuration on join")
		}
		if *wgDryRun {
			log.Println("warning: -wg-dry-run is on — peer changes are only reported, not applied")
		}

		scope, err := peerScope(*pool)
		if err != nil {
			return err
		}
		wake := make(chan struct{}, 1)
		server.SyncPeers = func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		runPeerSync(manager, registry, scope, *wgSync, *wgDryRun, wake)
	}

	if *tlsCert != "" {
		if err := httpServer.ListenAndServeTLS(*tlsCert, *tlsKey); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func splitList(value string) []string {
	var out []string
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func peerScope(pool string) (wgpeers.Scope, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(pool))
	if err != nil {
		return nil, fmt.Errorf("pool %q: %w", pool, err)
	}
	return func(peer wgpeers.Peer) bool {
		for _, allowed := range peer.AllowedIPs {
			if item, err := netip.ParsePrefix(strings.TrimSpace(allowed)); err == nil && prefix.Contains(item.Addr()) {
				return true
			}
		}
		return false
	}, nil
}

func runPeerSync(manager wgpeers.Manager, registry *coordinator.Registry, scope wgpeers.Scope, every time.Duration, dryRun bool, wake <-chan struct{}) {
	sync := func() {
		desired, err := registry.DevicePeers()
		if err != nil {
			log.Printf("wgpeers: не удалось прочитать устройства: %v", err)
			return
		}
		changes, err := wgpeers.Sync(manager, desired, scope, dryRun)
		if err != nil {
			log.Printf("wgpeers: %v", err)
			return
		}
		if len(changes) == 0 {
			return
		}
		for _, change := range changes {
			detail := change.Detail
			if dryRun {
				detail += " (только отчёт, изменений не вношу)"
			}
			log.Printf("wgpeers: %s %s — %s", change.Action, peerKey(change.Peer.PublicKey), detail)
		}
	}

	sync()
	if every <= 0 && wake == nil {
		return
	}
	go func() {
		var tick <-chan time.Time
		if every > 0 {
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			tick = ticker.C
		}
		for {
			select {
			case <-tick:
			case <-wake:
			}
			sync()
		}
	}()
}

func peerKey(key string) string {
	trimmed := strings.TrimSpace(key)
	if len(trimmed) <= 12 {
		return trimmed
	}
	return trimmed[:12] + "…"
}

func cmdToken(args []string) error {
	fs := flag.NewFlagSet("token", flag.ContinueOnError)
	dbPath := fs.String("db", "alceacoord.db", "SQLite database file")
	label := fs.String("label", "", "human-readable label for the token")
	meshIP := fs.String("mesh-ip", "", "pin the device to this mesh IP")
	ttlHours := fs.Int("ttl-hours", 0, "token lifetime in hours (0 = never expires)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := sqlitestore.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open store %s: %w", *dbPath, err)
	}
	defer store.Close()

	registry, err := coordinator.NewRegistry(store, coordinator.Options{})
	if err != nil {
		return err
	}

	var ttl time.Duration
	if *ttlHours > 0 {
		ttl = time.Duration(*ttlHours) * time.Hour
	}
	token, err := registry.CreateToken(*label, *meshIP, ttl)
	if err != nil {
		return err
	}
	fmt.Println(token.Value)
	return nil
}

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"alceacore.ru/alceamesh/internal/client"
	"alceacore.ru/alceamesh/internal/coordclient"
	"alceacore.ru/alceamesh/internal/coordinator"
	"alceacore.ru/alceamesh/internal/datadir"
	"alceacore.ru/alceamesh/internal/identity"
	"alceacore.ru/alceamesh/internal/ipc"
	"alceacore.ru/alceamesh/internal/naming"
	"alceacore.ru/alceamesh/internal/trust"
	buildversion "alceacore.ru/alceamesh/internal/version"
	"alceacore.ru/alceamesh/internal/wgconf"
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
		fmt.Printf("alceamesh-cli %s\n", buildversion.String())
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	case "ping":
		return cmdPing()
	case "status":
		return cmdStatus()
	case "show":
		return cmdShow(rest)
	case "uapi":
		return cmdUAPI(rest)
	case "up":
		return cmdUp(rest)
	case "down":
		return cmdDown(rest)
	case "coord":
		return cmdCoord(rest)
	case "ca":
		return cmdCA(rest)
	default:
		usage()
		return fmt.Errorf("unknown command %q", command)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `alceamesh-cli - AlceaMesh command line client

usage:
  alceamesh-cli ping                          check the service
  alceamesh-cli status                        show tunnels managed by the service
  alceamesh-cli up   [--name NAME] <conf>     bring a tunnel up via the service
  alceamesh-cli down <name>                   bring a tunnel down via the service
  alceamesh-cli show <conf>                   parse and print a normalized config (offline)
  alceamesh-cli uapi <conf>                   print the UAPI payload (offline)
  alceamesh-cli coord <sub> [flags]           talk to the coordinator (control plane)
  alceamesh-cli version

Coordinator subcommands: ping, version, devices, enroll, token, tokens, delete.
  alceamesh-cli coord enroll --token T --name NAME [--platform P] [--public-key PK]
  alceamesh-cli coord devices [--secret S | --admin-key K]
  alceamesh-cli coord token   --admin-key K [--label L] [--mesh-ip IP] [--ttl-hours N]

Commands that talk to the service require it to be running (alceameshd run).
Coordinator commands need --server (env ALCEAMESH_COORDINATOR).
`)
}

func cmdPing() error {
	c, err := dial()
	if err != nil {
		return err
	}
	defer c.Close()

	v, err := c.Version()
	if err != nil {
		return err
	}
	fmt.Printf("pong: version=%s pid=%d\n", v.Version, v.PID)
	return nil
}

func cmdStatus() error {
	c, err := dial()
	if err != nil {
		return err
	}
	defer c.Close()

	result, err := c.Status()
	if err != nil {
		return err
	}
	fmt.Printf("service version: %s\n", result.Version)
	if result.Version != "" && result.Version != buildversion.String() {
		fmt.Printf("  (the app is %s — закройте приложение и запустите установщик ещё раз: интерфейс и служба разошлись)\n", buildversion.String())
	}
	if len(result.Tunnels) == 0 {
		fmt.Println("no tunnels")
		return nil
	}
	for _, tunnel := range result.Tunnels {
		printTunnel(tunnel)
	}
	return nil
}

func cmdUp(args []string) error {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	name := fs.String("name", "", "tunnel name (default: derived from the config file name)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: alceamesh-cli up [--name NAME] <config.conf>")
	}
	path := fs.Arg(0)

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if _, err := wgconf.Parse(data); err != nil {
		return fmt.Errorf("invalid config %s: %w", path, err)
	}

	tunnelName := *name
	if tunnelName == "" {
		tunnelName = naming.TunnelFromPath(path)
	}

	c, err := dial()
	if err != nil {
		return err
	}
	defer c.Close()

	info, err := c.TunnelUp(ipc.TunnelUpParams{Name: tunnelName, ConfigText: string(data)})
	if err != nil {
		return err
	}
	printTunnel(*info)
	return nil
}

func cmdDown(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: alceamesh-cli down <name>")
	}
	c, err := dial()
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.TunnelDown(args[0]); err != nil {
		return err
	}
	fmt.Printf("tunnel %q is down\n", args[0])
	return nil
}

func cmdShow(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: alceamesh-cli show <config.conf>")
	}
	cfg, err := wgconf.ParseFile(args[0])
	if err != nil {
		return err
	}
	fmt.Print(string(cfg.Marshal()))
	return nil
}

func cmdUAPI(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: alceamesh-cli uapi <config.conf>")
	}
	cfg, err := wgconf.ParseFile(args[0])
	if err != nil {
		return err
	}
	uapi, err := cfg.ToUAPI()
	if err != nil {
		return err
	}
	fmt.Print(uapi)
	return nil
}

func dial() (*client.Client, error) {
	c, err := client.Dial()
	if err != nil {
		return nil, fmt.Errorf("cannot reach the AlceaMesh service: %w (is \"alceameshd run\" running?)", err)
	}
	return c, nil
}

func printTunnel(tunnel ipc.TunnelInfo) {
	state := "down"
	if tunnel.Running {
		state = "up"
	}
	fmt.Printf("tunnel %q [%s]\n", tunnel.Name, state)
	if len(tunnel.Addresses) > 0 {
		fmt.Printf("  addresses: %s\n", strings.Join(tunnel.Addresses, ", "))
	}
	if tunnel.MTU > 0 {
		fmt.Printf("  mtu: %d\n", tunnel.MTU)
	}
	if len(tunnel.DNS) > 0 {
		fmt.Printf("  dns: %s\n", strings.Join(tunnel.DNS, ", "))
	}
	if len(tunnel.EndpointRoutes) > 0 {
		fmt.Printf("  server routes: %s\n", strings.Join(tunnel.EndpointRoutes, ", "))
	} else if tunnel.Running && tunnel.ServerRouteNeeded {
		fmt.Println("  server routes: none — трафик к серверу пойдёт внутрь туннеля, соединения не будет")
	}
	for i, peer := range tunnel.Peers {
		fmt.Printf("  peer %d: endpoint=%s allowed_ips=%s\n", i+1, peer.Endpoint, strings.Join(peer.AllowedIPs, ", "))
		if peer.LiveEndpoint != "" && peer.LiveEndpoint != peer.Endpoint {
			fmt.Printf("    live endpoint: %s\n", peer.LiveEndpoint)
		}
		if tunnel.Running && peer.HasStats {
			fmt.Printf("    handshake: %s\n", describeHandshake(peer))
			fmt.Printf("    traffic: %s received, %s sent\n", humanBytes(peer.RxBytes), humanBytes(peer.TxBytes))
		}
	}
}

func describeHandshake(peer ipc.PeerInfo) string {
	switch {
	case peer.HandshakeAge < 0:
		return "never — сервер не подтверждает соединение"
	case peer.HandshakeAge == 0:
		return "just now"
	case peer.HandshakeAge == 1:
		return "1 second ago"
	case peer.HandshakeAge < 60:
		return fmt.Sprintf("%d seconds ago", peer.HandshakeAge)
	case peer.HandshakeAge < 3600:
		return fmt.Sprintf("%d minutes ago", peer.HandshakeAge/60)
	default:
		return fmt.Sprintf("%d hours ago", peer.HandshakeAge/3600)
	}
}

func humanBytes(value int64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	number := float64(value)
	index := -1
	for number >= unit && index < len(units)-1 {
		number /= unit
		index++
	}
	return fmt.Sprintf("%.1f %s", number, units[index])
}

type coordFlags struct {
	server   string
	secret   string
	adminKey string
}

func newCoordFlagSet(name string) (*flag.FlagSet, *coordFlags) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	flags := &coordFlags{}
	fs.StringVar(&flags.server, "server", os.Getenv("ALCEAMESH_COORDINATOR"), "coordinator base URL (env ALCEAMESH_COORDINATOR)")
	fs.StringVar(&flags.secret, "secret", os.Getenv("ALCEAMESH_DEVICE_SECRET"), "device secret (env ALCEAMESH_DEVICE_SECRET)")
	fs.StringVar(&flags.adminKey, "admin-key", os.Getenv("ALCEAMESH_ADMIN_KEY"), "admin key (env ALCEAMESH_ADMIN_KEY)")
	return fs, flags
}

const adminKeyHint = `ключ администратора не задан: передайте --admin-key или задайте переменную ALCEAMESH_ADMIN_KEY (на сервере: export ALCEAMESH_ADMIN_KEY="$(sudo sed -n 's/^ALCEAMESH_ADMIN_KEY=//p' /etc/alceacoord.env | tr -d '"')")`

func (f *coordFlags) client(auth string) (*coordclient.Client, error) {
	if f.server == "" {
		return nil, fmt.Errorf("coordinator URL is required (--server or ALCEAMESH_COORDINATOR)")
	}
	options, err := coordinatorOptions(f.server, auth)
	if err != nil {
		return nil, err
	}
	return coordclient.NewClient(options)
}

func coordinatorOptions(server, auth string) (coordclient.Options, error) {
	options := coordclient.Options{
		Endpoints: []coordclient.Endpoint{{Name: "server", BaseURL: server}},
		Auth:      auth,
		Timeout:   12 * time.Second,
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(server)), "https://") {
		return options, nil
	}
	config, err := trust.TLSConfig()
	if err != nil {
		return options, err
	}
	options.TLS = config
	return options, nil
}

func (f *coordFlags) adminClient() (*coordclient.Client, error) {
	if f.adminKey == "" {
		return nil, fmt.Errorf(adminKeyHint)
	}
	return f.client(f.adminKey)
}

func cmdCoord(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: alceamesh-cli coord <ping|version|devices|enroll|invite|invites|revoke|token|tokens|delete> [flags]")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ping":
		return cmdCoordPing(rest)
	case "version":
		return cmdCoordVersion(rest)
	case "devices":
		return cmdCoordDevices(rest)
	case "enroll":
		return cmdCoordEnroll(rest)
	case "invite":
		return cmdCoordInvite(rest)
	case "invites":
		return cmdCoordInvites(rest)
	case "revoke":
		return cmdCoordRevoke(rest)
	case "token":
		return cmdCoordToken(rest)
	case "tokens":
		return cmdCoordTokens(rest)
	case "delete":
		return cmdCoordDelete(rest)
	default:
		return fmt.Errorf("unknown coord subcommand %q", sub)
	}
}

func cmdCoordPing(args []string) error {
	fs, flags := newCoordFlagSet("coord ping")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := flags.client(flags.secret)
	if err != nil {
		return err
	}
	if err := c.Ping(); err != nil {
		return err
	}
	fmt.Println("coordinator: pong")
	return nil
}

func cmdCoordVersion(args []string) error {
	fs, flags := newCoordFlagSet("coord version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := flags.client("")
	if err != nil {
		return err
	}
	value, err := c.Version()
	if err != nil {
		return err
	}
	fmt.Printf("coordinator version: %s\n", value)
	return nil
}

func cmdCoordDevices(args []string) error {
	fs, flags := newCoordFlagSet("coord devices")
	pending := fs.Bool("pending", false, "show only devices that still need a signing key (attach)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	auth := flags.secret
	if auth == "" {
		auth = flags.adminKey
	}
	c, err := flags.client(auth)
	if err != nil {
		return err
	}
	var devices []coordinator.DeviceView
	if *pending {
		devices, err = c.DevicesPending()
	} else {
		devices, err = c.Devices()
	}
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		fmt.Println("no devices")
		return nil
	}
	fmt.Printf("%-20s %-16s %-8s %-9s %-9s %s\n", "NAME", "MESH IP", "STATE", "SIGNING", "PLATFORM", "ID")
	for _, device := range devices {
		state := "offline"
		if device.Online {
			state = "online"
		}
		signing := "ok"
		switch {
		case device.Revoked():
			signing = "revoked"
		case device.SignPublicKey == "":
			signing = "pending"
		}
		fmt.Printf("%-20s %-16s %-8s %-9s %-9s %s\n", device.Name, device.MeshIP, state, signing, device.Platform, device.ID)
	}
	return nil
}

func cmdCoordInvite(args []string) error {
	fs, flags := newCoordFlagSet("coord invite")
	label := fs.String("label", "", "who the invitation is for")
	meshIP := fs.String("mesh-ip", "", "pin the new device to this mesh IP")
	uses := fs.Int("uses", 1, "how many devices may use it")
	ttlHours := fs.Int("ttl-hours", 0, "lifetime in hours (0 = never expires)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := flags.adminClient()
	if err != nil {
		return err
	}
	var ttl time.Duration
	if *ttlHours > 0 {
		ttl = time.Duration(*ttlHours) * time.Hour
	}
	invitation, code, err := c.CreateInvite(*label, *meshIP, *uses, ttl)
	if err != nil {
		return err
	}
	fmt.Println(code)
	fmt.Fprintf(os.Stderr, "id: %s\n", invitation.ID)
	if !invitation.ExpiresAt.IsZero() {
		fmt.Fprintf(os.Stderr, "expires: %s\n", invitation.ExpiresAt.Local().Format(time.RFC3339))
	}
	fmt.Fprintf(os.Stderr, "uses: %d\n", invitation.MaxUses)
	fmt.Fprintln(os.Stderr, "передайте код человеку: он вводится в приложении при первом подключении, повторно код не показывается.")
	return nil
}

func cmdCoordInvites(args []string) error {
	fs, flags := newCoordFlagSet("coord invites")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := flags.adminClient()
	if err != nil {
		return err
	}
	invitations, err := c.Invites()
	if err != nil {
		return err
	}
	if len(invitations) == 0 {
		fmt.Println("no invitations")
		return nil
	}
	fmt.Printf("%-18s %-16s %-9s %-8s %s\n", "ID", "LABEL", "STATE", "USES", "EXPIRES")
	for _, invitation := range invitations {
		state := "active"
		switch {
		case invitation.Revoked():
			state = "revoked"
		case invitation.Expired(time.Now()):
			state = "expired"
		case invitation.Exhausted():
			state = "used up"
		}
		expires := "never"
		if !invitation.ExpiresAt.IsZero() {
			expires = invitation.ExpiresAt.Local().Format("2006-01-02 15:04")
		}
		fmt.Printf("%-18s %-16s %-9s %d/%-6d %s\n", invitation.ID, invitation.Label, state, invitation.Uses, invitation.MaxUses, expires)
	}
	return nil
}

func cmdCoordRevoke(args []string) error {
	fs, flags := newCoordFlagSet("coord revoke")
	invite := fs.String("invite", "", "revoke this invitation by id")
	device := fs.String("device", "", "revoke this device by id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if (*invite == "") == (*device == "") {
		return fmt.Errorf("usage: alceamesh-cli coord revoke --invite ID | --device ID")
	}
	c, err := flags.adminClient()
	if err != nil {
		return err
	}
	if *invite != "" {
		invitation, err := c.RevokeInvite(*invite)
		if err != nil {
			return err
		}
		fmt.Printf("invitation %q revoked\n", invitation.ID)
		return nil
	}
	revoked, err := c.RevokeDevice(*device)
	if err != nil {
		return err
	}
	fmt.Printf("device %q revoked: it can no longer announce itself, hear heartbeats or sign requests\n", revoked.Name)
	return nil
}

func cmdCoordEnroll(args []string) error {
	fs, flags := newCoordFlagSet("coord enroll")
	token := fs.String("token", "", "enrollment token (legacy scheme)")
	invite := fs.String("invite", "", "invitation code (new scheme)")
	name := fs.String("name", "", "device name (required)")
	platform := fs.String("platform", runtime.GOOS, "device platform")
	publicKey := fs.String("public-key", "", "WireGuard public key")
	signDir := fs.String("identity-dir", "", "where to keep the device signing key (default: data folder)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *name == "" || (*token == "" && *invite == "") {
		return fmt.Errorf("usage: alceamesh-cli coord enroll (--token T | --invite CODE) --name NAME [--platform P] [--public-key PK] [--identity-dir DIR]")
	}
	c, err := flags.client("")
	if err != nil {
		return err
	}

	if *invite != "" {
		dir := *signDir
		if dir == "" {
			dir = filepath.Join(datadir.Dir(), "identity")
		}
		key, err := identity.LoadOrCreate(dir)
		if err != nil {
			return err
		}
		result, err := c.EnrollWithInvite(*invite, *name, *platform, *publicKey, key.PublicKey(), key)
		if err != nil {
			return err
		}
		fmt.Printf("device %q enrolled by invitation\n", result.Device.Name)
		fmt.Printf("  id:          %s\n", result.Device.ID)
		fmt.Printf("  mesh ip:     %s\n", result.Device.MeshIP)
		fmt.Printf("  signing key: %s\n", result.Device.SignPublicKey)
		fmt.Printf("  key folder:  %s\n", dir)
		fmt.Printf("  secret:      %s\n", result.Secret)
		return nil
	}

	result, err := c.Enroll(*token, *name, *publicKey, *platform)
	if err != nil {
		return err
	}
	fmt.Printf("device %q enrolled\n", result.Device.Name)
	fmt.Printf("  id:      %s\n", result.Device.ID)
	fmt.Printf("  mesh ip: %s\n", result.Device.MeshIP)
	fmt.Printf("  secret:  %s\n", result.Secret)
	fmt.Println("store the secret: it is the device credential for heartbeats and the device list.")
	return nil
}

func cmdCoordToken(args []string) error {
	fs, flags := newCoordFlagSet("coord token")
	label := fs.String("label", "", "token label")
	meshIP := fs.String("mesh-ip", "", "pin the device to this mesh IP")
	ttlHours := fs.Int("ttl-hours", 0, "token lifetime in hours (0 = never expires)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if flags.adminKey == "" {
		return fmt.Errorf("admin key is required (--admin-key or ALCEAMESH_ADMIN_KEY)")
	}
	c, err := flags.client(flags.adminKey)
	if err != nil {
		return err
	}
	var ttl time.Duration
	if *ttlHours > 0 {
		ttl = time.Duration(*ttlHours) * time.Hour
	}
	token, err := c.CreateToken(*label, *meshIP, ttl)
	if err != nil {
		return err
	}
	fmt.Println(token.Value)
	return nil
}

func cmdCoordTokens(args []string) error {
	fs, flags := newCoordFlagSet("coord tokens")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if flags.adminKey == "" {
		return fmt.Errorf("admin key is required (--admin-key or ALCEAMESH_ADMIN_KEY)")
	}
	c, err := flags.client(flags.adminKey)
	if err != nil {
		return err
	}
	tokens, err := c.Tokens()
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		fmt.Println("no tokens")
		return nil
	}
	for _, token := range tokens {
		state := "unused"
		if token.UsedBy != "" {
			state = "used by " + token.UsedBy
		}
		fmt.Printf("%s  %-20s label=%q mesh_ip=%s\n", token.Value, state, token.Label, token.MeshIP)
	}
	return nil
}

func cmdCoordDelete(args []string) error {
	fs, flags := newCoordFlagSet("coord delete")
	id := fs.String("id", "", "device id")
	name := fs.String("name", "", "delete the only device with this name")
	meshIP := fs.String("mesh-ip", "", "delete the device with this mesh address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if flags.adminKey == "" {
		return fmt.Errorf(adminKeyHint)
	}
	c, err := flags.client(flags.adminKey)
	if err != nil {
		return err
	}

	target := strings.TrimSpace(*id)
	if target == "" && (strings.TrimSpace(*name) != "" || strings.TrimSpace(*meshIP) != "") {
		devices, err := c.Devices()
		if err != nil {
			return err
		}
		target, err = pickDevice(devices, strings.TrimSpace(*name), strings.TrimSpace(*meshIP))
		if err != nil {
			return err
		}
	}
	if target == "" {
		return fmt.Errorf("usage: alceamesh-cli coord delete (--id ID | --name NAME | --mesh-ip IP) --admin-key K")
	}
	if err := c.DeleteDevice(target); err != nil {
		return err
	}
	fmt.Printf("device %q removed\n", target)
	return nil
}

func pickDevice(devices []coordinator.DeviceView, name, meshIP string) (string, error) {
	var matches []coordinator.DeviceView
	for _, device := range devices {
		if name != "" && !strings.EqualFold(device.Name, name) {
			continue
		}
		if meshIP != "" && device.MeshIP != meshIP {
			continue
		}
		matches = append(matches, device)
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no device matches")
	case 1:
		return matches[0].ID, nil
	default:
		variants := make([]string, 0, len(matches))
		for _, match := range matches {
			variants = append(variants, match.Name+"="+match.ID)
		}
		return "", fmt.Errorf("several devices match (%s): use --id", strings.Join(variants, ", "))
	}
}

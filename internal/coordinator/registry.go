package coordinator

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"

	"alceacore.ru/alceamesh/internal/identity"
	"alceacore.ru/alceamesh/internal/wgpeers"
)

const (
	DefaultPresenceTTL = 90 * time.Second
	DefaultPool        = "10.0.0.0/24"

	SignalTTL      = 2 * time.Minute
	signalBoxLimit = 32
	maxCandidates  = 8

	DefaultInviteUses = 1
	inviteCodeBytes   = 16
)

var (
	ErrInviteUnknown   = errors.New("invitation code is unknown")
	ErrInviteExpired   = errors.New("invitation has expired")
	ErrInviteRevoked   = errors.New("invitation was revoked")
	ErrInviteExhausted = errors.New("invitation has no uses left")
	ErrDeviceRevoked   = errors.New("device was revoked")
	ErrUnknownDevice   = errors.New("unknown device")
	ErrNotAttachable   = errors.New("device is not eligible for attaching")
)

type Options struct {
	Pool        string
	PresenceTTL time.Duration
	Now         func() time.Time
}

type Registry struct {
	store Store
	pool  netip.Prefix
	ttl   time.Duration
	now   func() time.Time

	signalMu  sync.Mutex
	signalBox map[string][]Signal
}

func NewRegistry(store Store, opts Options) (*Registry, error) {
	poolValue := opts.Pool
	if poolValue == "" {
		poolValue = DefaultPool
	}
	pool, err := netip.ParsePrefix(poolValue)
	if err != nil {
		return nil, fmt.Errorf("parse pool %q: %w", poolValue, err)
	}
	ttl := opts.PresenceTTL
	if ttl <= 0 {
		ttl = DefaultPresenceTTL
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Registry{store: store, pool: pool.Masked(), ttl: ttl, now: now, signalBox: make(map[string][]Signal)}, nil
}

func (r *Registry) PresenceTTL() time.Duration {
	return r.ttl
}

func (r *Registry) CreateToken(label, meshIP string, ttl time.Duration) (*Token, error) {
	if meshIP != "" {
		if _, err := netip.ParseAddr(meshIP); err != nil {
			return nil, fmt.Errorf("invalid mesh ip %q: %w", meshIP, err)
		}
	}
	value, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	now := r.now()
	token := Token{Value: value, Label: label, MeshIP: meshIP, CreatedAt: now}
	if ttl > 0 {
		token.ExpiresAt = now.Add(ttl)
	}
	if err := r.store.PutToken(token); err != nil {
		return nil, err
	}
	return &token, nil
}

func (r *Registry) Tokens() ([]Token, error) {
	return r.store.ListTokens()
}

func (r *Registry) Enroll(req EnrollRequest) (*Device, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("device name is required")
	}

	token, ok, err := r.store.GetToken(req.Token)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("unknown enrollment token")
	}
	now := r.now()
	if token.Expired(now) {
		return nil, fmt.Errorf("enrollment token has expired")
	}
	if token.Used() {
		return nil, fmt.Errorf("enrollment token has already been used")
	}

	meshIP, err := r.assignMeshIP(token.MeshIP)
	if err != nil {
		return nil, err
	}

	id, err := randomHex(8)
	if err != nil {
		return nil, err
	}
	secret, err := randomHex(32)
	if err != nil {
		return nil, err
	}

	device := Device{
		ID:            id,
		Secret:        secret,
		Name:          name,
		PublicKey:     strings.TrimSpace(req.PublicKey),
		SignPublicKey: strings.TrimSpace(req.SignPublicKey),
		MeshIP:        meshIP,
		Platform:      strings.TrimSpace(req.Platform),
		EnrolledAt:    now,
		LastSeen:      now,
		Legacy:        true,
	}
	if err := r.store.PutDevice(device); err != nil {
		return nil, err
	}

	token.UsedBy = device.ID
	if err := r.store.PutToken(token); err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *Registry) CreateInvite(label, meshIP string, uses int, ttl time.Duration) (*Invitation, string, error) {
	if meshIP != "" {
		if _, err := netip.ParseAddr(meshIP); err != nil {
			return nil, "", fmt.Errorf("invalid mesh ip %q: %w", meshIP, err)
		}
	}
	if uses <= 0 {
		uses = DefaultInviteUses
	}

	code, err := randomHex(inviteCodeBytes)
	if err != nil {
		return nil, "", err
	}
	id, err := randomHex(8)
	if err != nil {
		return nil, "", err
	}

	now := r.now()
	invitation := Invitation{
		ID:        id,
		CodeHash:  HashInviteCode(code),
		Label:     strings.TrimSpace(label),
		MeshIP:    meshIP,
		MaxUses:   uses,
		CreatedAt: now,
	}
	if ttl > 0 {
		invitation.ExpiresAt = now.Add(ttl)
	}
	if err := r.store.PutInvitation(invitation); err != nil {
		return nil, "", err
	}
	return &invitation, code, nil
}

func (r *Registry) Invites() ([]Invitation, error) {
	return r.store.ListInvitations()
}

func (r *Registry) RevokeInvite(id string) (*Invitation, error) {
	invitation, ok, err := r.store.GetInvitation(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrInviteUnknown
	}
	if invitation.Revoked() {
		return &invitation, nil
	}
	invitation.RevokedAt = r.now()
	if err := r.store.PutInvitation(invitation); err != nil {
		return nil, err
	}
	return &invitation, nil
}

func (r *Registry) DeleteInvitation(id string) error {
	return r.store.DeleteInvitation(strings.TrimSpace(id))
}

func (r *Registry) EnrollWithInvite(req InviteEnrollRequest) (*Device, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("device name is required")
	}
	signKey, err := validateSignKey(req.SignPublicKey)
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return nil, fmt.Errorf("invitation code is required")
	}

	invitation, ok, err := r.store.GetInvitationByHash(HashInviteCode(code))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrInviteUnknown
	}
	now := r.now()
	switch {
	case invitation.Revoked():
		return nil, ErrInviteRevoked
	case invitation.Expired(now):
		return nil, ErrInviteExpired
	case invitation.Exhausted():
		return nil, ErrInviteExhausted
	}

	if existing, found, err := r.store.GetDeviceByPublicKey(strings.TrimSpace(req.PublicKey)); err != nil {
		return nil, err
	} else if found && !existing.Revoked() {
		if registered := strings.TrimSpace(existing.SignPublicKey); registered != "" && registered != signKey {
			return nil, fmt.Errorf("device %s is already registered with another signing key", existing.ID)
		}
		existing.SignPublicKey = signKey
		existing.Name = name
		existing.Platform = strings.TrimSpace(req.Platform)
		existing.Legacy = false
		existing.LastSeen = now
		if strings.TrimSpace(existing.PresharedKey) == "" {
			psk, err := randomKey()
			if err != nil {
				return nil, err
			}
			existing.PresharedKey = psk
		}
		if pinned := strings.TrimSpace(invitation.MeshIP); pinned != "" {
			existing.MeshIP = pinned
		}
		if err := r.store.PutDevice(existing); err != nil {
			return nil, err
		}
		invitation.Uses++
		if err := r.store.PutInvitation(invitation); err != nil {
			return nil, err
		}
		return &existing, nil
	}

	meshIP, err := r.assignMeshIP(invitation.MeshIP)
	if err != nil {
		return nil, err
	}
	id, err := randomHex(8)
	if err != nil {
		return nil, err
	}
	secret, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	psk, err := randomKey()
	if err != nil {
		return nil, err
	}

	device := Device{
		ID:            id,
		Secret:        secret,
		Name:          name,
		PublicKey:     strings.TrimSpace(req.PublicKey),
		PresharedKey:  psk,
		SignPublicKey: signKey,
		MeshIP:        meshIP,
		Platform:      strings.TrimSpace(req.Platform),
		EnrolledAt:    now,
		LastSeen:      now,
	}
	if err := r.store.PutDevice(device); err != nil {
		return nil, err
	}

	invitation.Uses++
	if err := r.store.PutInvitation(invitation); err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *Registry) DeviceByID(id string) (*Device, error) {
	device, ok, err := r.store.GetDevice(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrUnknownDevice
	}
	return &device, nil
}

func (r *Registry) DeviceByWGKey(publicKey string) (*Device, error) {
	key := strings.TrimSpace(publicKey)
	if key == "" {
		return nil, fmt.Errorf("wireguard public key is required")
	}
	device, ok, err := r.store.GetDeviceByPublicKey(key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrUnknownDevice
	}
	return &device, nil
}

func (r *Registry) RevokeDevice(id string) (*Device, error) {
	device, ok, err := r.store.GetDevice(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrUnknownDevice
	}
	if device.Revoked() {
		return &device, nil
	}
	device.RevokedAt = r.now()
	if err := r.store.PutDevice(device); err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *Registry) AttachDevice(id, signPublicKey string) (*Device, error) {
	signKey, err := validateSignKey(signPublicKey)
	if err != nil {
		return nil, err
	}
	device, ok, err := r.store.GetDevice(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrUnknownDevice
	}
	if device.Revoked() {
		return nil, ErrDeviceRevoked
	}
	if !device.Attachable() {
		return nil, ErrNotAttachable
	}

	device.SignPublicKey = signKey
	if err := r.store.PutDevice(device); err != nil {
		return nil, err
	}
	return &device, nil
}

func validateSignKey(value string) (string, error) {
	signKey := strings.TrimSpace(value)
	if signKey == "" {
		return "", fmt.Errorf("signing public key is required")
	}
	if _, err := identity.ParsePublicKey(signKey); err != nil {
		return "", err
	}
	return signKey, nil
}

func (r *Registry) Authenticate(secret string) (*Device, error) {
	if secret == "" {
		return nil, fmt.Errorf("missing device secret")
	}
	device, ok, err := r.store.GetDeviceBySecret(secret)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrUnknownDevice
	}
	if device.Revoked() {
		return nil, ErrDeviceRevoked
	}
	return &device, nil
}

func (r *Registry) Heartbeat(secret string) (*Device, error) {
	device, err := r.Authenticate(secret)
	if err != nil {
		return nil, err
	}
	device.LastSeen = r.now()
	if err := r.store.PutDevice(*device); err != nil {
		return nil, err
	}
	return device, nil
}

func (r *Registry) DevicePeers() ([]wgpeers.Peer, error) {
	devices, err := r.store.ListDevices()
	if err != nil {
		return nil, err
	}
	peers := make([]wgpeers.Peer, 0, len(devices))
	for _, device := range devices {
		key := strings.TrimSpace(device.PublicKey)
		address := strings.TrimSpace(device.MeshIP)
		if key == "" || address == "" || device.Revoked() {
			continue
		}
		addr, err := netip.ParseAddr(address)
		if err != nil {
			continue
		}
		peers = append(peers, wgpeers.Peer{
			PublicKey:    key,
			PresharedKey: strings.TrimSpace(device.PresharedKey),
			AllowedIPs:   []string{netip.PrefixFrom(addr, addr.BitLen()).String()},
		})
	}
	return peers, nil
}

func (r *Registry) Devices() ([]DeviceView, error) {
	devices, err := r.store.ListDevices()
	if err != nil {
		return nil, err
	}
	now := r.now()
	views := make([]DeviceView, 0, len(devices))
	for _, device := range devices {
		views = append(views, DeviceView{Device: device, Online: r.online(device, now)})
	}
	return views, nil
}

func (r *Registry) Announce(req AnnounceRequest) (*Device, error) {
	publicKey := strings.TrimSpace(req.PublicKey)
	if publicKey == "" {
		return nil, fmt.Errorf("public key is required")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "device"
	}

	now := r.now()
	device, found, err := r.store.GetDeviceByPublicKey(publicKey)
	if err != nil {
		return nil, err
	}
	if found && device.Revoked() {
		return nil, ErrDeviceRevoked
	}
	if !found {
		id, err := randomHex(8)
		if err != nil {
			return nil, err
		}
		secret, err := randomHex(32)
		if err != nil {
			return nil, err
		}
		device = Device{ID: id, Secret: secret, PublicKey: publicKey, EnrolledAt: now, Legacy: true}
	}

	device.Name = name
	device.Platform = strings.TrimSpace(req.Platform)
	device.Available = req.Available
	device.LastSeen = now

	meshIP, err := r.resolveMeshIP(req.MeshIP, device.ID, device.MeshIP)
	if err != nil {
		return nil, err
	}
	device.MeshIP = meshIP

	if err := r.store.PutDevice(device); err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *Registry) resolveMeshIP(requested, exceptID, current string) (string, error) {
	if requested != "" {
		used, err := r.ipInUse(requested, exceptID)
		if err != nil {
			return "", err
		}
		if !used {
			return requested, nil
		}
	}
	if current != "" {
		return current, nil
	}
	return r.nextFreeIP()
}

func (r *Registry) Peers(availableOnly bool) ([]DeviceView, error) {
	devices, err := r.store.ListDevices()
	if err != nil {
		return nil, err
	}
	now := r.now()
	views := make([]DeviceView, 0, len(devices))
	for _, device := range devices {
		if device.Revoked() {
			continue
		}
		if availableOnly && !device.Available {
			continue
		}
		views = append(views, DeviceView{Device: device, Online: r.online(device, now)})
	}
	return views, nil
}

func (r *Registry) PostSignal(signal Signal) error {
	signal.From = strings.TrimSpace(signal.From)
	signal.To = strings.TrimSpace(signal.To)
	signal.Kind = strings.TrimSpace(signal.Kind)

	if signal.From == "" || signal.To == "" {
		return fmt.Errorf("from and to are required")
	}
	if signal.From == signal.To {
		return fmt.Errorf("cannot signal yourself")
	}
	if signal.Kind == "" {
		return fmt.Errorf("kind is required")
	}

	signal.At = r.now()
	signal.Candidates = dedupeCandidates(signal.Candidates)

	r.signalMu.Lock()
	defer r.signalMu.Unlock()

	box := r.liveSignalsLocked(signal.To)
	if len(box) >= signalBoxLimit {
		box = box[1:]
	}
	r.signalBox[signal.To] = append(box, signal)
	return nil
}

func (r *Registry) TakeSignals(peer string) []Signal {
	peer = strings.TrimSpace(peer)
	if peer == "" {
		return nil
	}

	r.signalMu.Lock()
	defer r.signalMu.Unlock()

	box := r.liveSignalsLocked(peer)
	delete(r.signalBox, peer)
	return box
}

func (r *Registry) liveSignalsLocked(peer string) []Signal {
	stored := r.signalBox[peer]
	if len(stored) == 0 {
		return nil
	}

	now := r.now()
	live := make([]Signal, 0, len(stored))
	for _, signal := range stored {
		if now.Sub(signal.At) <= SignalTTL {
			live = append(live, signal)
		}
	}
	return live
}

func dedupeCandidates(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
		if len(out) == maxCandidates {
			break
		}
	}
	return out
}

func (r *Registry) DeleteDevice(id string) error {
	return r.store.DeleteDevice(id)
}

func (r *Registry) online(device Device, now time.Time) bool {
	return !device.LastSeen.IsZero() && now.Sub(device.LastSeen) < r.ttl
}

func (r *Registry) assignMeshIP(requested string) (string, error) {
	if requested != "" {
		used, err := r.ipInUse(requested, "")
		if err != nil {
			return "", err
		}
		if used {
			return "", fmt.Errorf("mesh ip %s is already in use", requested)
		}
		return requested, nil
	}
	return r.nextFreeIP()
}

func (r *Registry) nextFreeIP() (string, error) {
	devices, err := r.store.ListDevices()
	if err != nil {
		return "", err
	}
	used := make(map[netip.Addr]bool, len(devices))
	for _, device := range devices {
		if addr, err := netip.ParseAddr(device.MeshIP); err == nil {
			used[addr] = true
		}
	}

	network := r.pool.Addr()
	gateway := true
	for addr := network; r.pool.Contains(addr); addr = addr.Next() {
		if addr == network {
			continue
		}
		if !r.pool.Contains(addr.Next()) {
			break
		}
		if gateway {
			gateway = false
			continue
		}
		if used[addr] {
			continue
		}
		return addr.String(), nil
	}
	return "", fmt.Errorf("no free addresses in pool %s", r.pool)
}

func (r *Registry) ipInUse(meshIP, exceptID string) (bool, error) {
	devices, err := r.store.ListDevices()
	if err != nil {
		return false, err
	}
	for _, device := range devices {
		if device.ID != exceptID && device.MeshIP == meshIP {
			return true, nil
		}
	}
	return false, nil
}

func randomKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("random key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

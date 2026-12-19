package wgpeers

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

type Peer struct {
	PublicKey    string
	PresharedKey string
	AllowedIPs   []string
}

type Interface struct {
	Name  string
	Peers []string
}

type Manager interface {
	List() ([]Peer, error)
	Add(peer Peer) error
	Update(peer Peer) error
	Remove(publicKey string) error
}

type Change struct {
	Action string
	Peer   Peer
	Detail string
}

const (
	ActionAdd    = "add"
	ActionUpdate = "update"
	ActionRemove = "remove"
)

type Scope func(peer Peer) bool

func Plan(current, desired []Peer, scope Scope) []Change {
	byKey := make(map[string]Peer, len(current))
	for _, peer := range current {
		byKey[strings.TrimSpace(peer.PublicKey)] = peer
	}

	var changes []Change
	wanted := make(map[string]bool, len(desired))
	for _, peer := range desired {
		key := strings.TrimSpace(peer.PublicKey)
		if key == "" {
			continue
		}
		wanted[key] = true
		existing, found := byKey[key]
		switch {
		case !found:
			changes = append(changes, Change{Action: ActionAdd, Peer: peer, Detail: "нет в интерфейсе"})
		case !samePeer(existing, peer):
			changes = append(changes, Change{Action: ActionUpdate, Peer: peer, Detail: describeDifference(existing, peer)})
		}
	}

	for _, peer := range current {
		key := strings.TrimSpace(peer.PublicKey)
		if key == "" || wanted[key] {
			continue
		}
		if scope != nil && !scope(peer) {
			continue
		}
		changes = append(changes, Change{Action: ActionRemove, Peer: peer, Detail: "нет в реестре"})
	}

	sort.SliceStable(changes, func(i, j int) bool {
		return actionOrder(changes[i].Action) < actionOrder(changes[j].Action)
	})
	return changes
}

func actionOrder(action string) int {
	switch action {
	case ActionUpdate:
		return 0
	case ActionAdd:
		return 1
	default:
		return 2
	}
}

func Apply(manager Manager, changes []Change) error {
	if manager == nil {
		return errors.New("wgpeers: a manager is required")
	}
	var failures []string
	for _, change := range changes {
		var err error
		switch change.Action {
		case ActionAdd:
			err = manager.Add(change.Peer)
		case ActionUpdate:
			err = manager.Update(change.Peer)
		case ActionRemove:
			err = manager.Remove(change.Peer.PublicKey)
		default:
			err = fmt.Errorf("unknown action %q", change.Action)
		}
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s %s: %v", change.Action, shortKey(change.Peer.PublicKey), err))
		}
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "; "))
	}
	return nil
}

func Sync(manager Manager, desired []Peer, scope Scope, dryRun bool) ([]Change, error) {
	current, err := manager.List()
	if err != nil {
		return nil, err
	}
	changes := Plan(current, desired, scope)
	if dryRun || len(changes) == 0 {
		return changes, nil
	}
	return changes, Apply(manager, changes)
}

func samePeer(first, second Peer) bool {
	if strings.TrimSpace(first.PresharedKey) != strings.TrimSpace(second.PresharedKey) {
		return false
	}
	return sameSet(first.AllowedIPs, second.AllowedIPs)
}

func describeDifference(current, desired Peer) string {
	var reasons []string
	if strings.TrimSpace(current.PresharedKey) != strings.TrimSpace(desired.PresharedKey) {
		reasons = append(reasons, "изменился общий ключ")
	}
	if !sameSet(current.AllowedIPs, desired.AllowedIPs) {
		reasons = append(reasons, fmt.Sprintf("адреса: было %s, стало %s",
			strings.Join(sorted(current.AllowedIPs), ","), strings.Join(sorted(desired.AllowedIPs), ",")))
	}
	if len(reasons) == 0 {
		return "изменилось"
	}
	return strings.Join(reasons, "; ")
}

func sameSet(first, second []string) bool {
	left := sorted(first)
	right := sorted(second)
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func sorted(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	sort.Strings(out)
	return out
}

func shortKey(key string) string {
	trimmed := strings.TrimSpace(key)
	if len(trimmed) <= 12 {
		return trimmed
	}
	return trimmed[:12] + "…"
}

package wg

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// WGRouteExit binds a set of destinations to one concrete device in a site.
// A nil hub list preserves the legacy self-egress configuration; [] withdraws it.
type WGRouteExit struct {
	SiteID   int64    `json:"site_id"`
	DeviceID int64    `json:"device_id"`
	CIDRs    []string `json:"cidrs"`
	Enabled  bool     `json:"enabled"`
	MTU      int      `json:"mtu,omitempty"`
}

func publishedCIDRs(h *WGHub) []string {
	if h == nil {
		return nil
	}
	if h.RouteExits == nil {
		return h.AdvertisedRoutes
	}
	var out []string
	for _, e := range h.RouteExits {
		if e.Enabled {
			out = append(out, e.CIDRs...)
		}
	}
	return out
}

func exitOwnedCIDRs(h *WGHub, deviceID int64) []string {
	var out []string
	for _, e := range h.RouteExits {
		if e.Enabled && e.DeviceID == deviceID {
			out = append(out, e.CIDRs...)
		}
	}
	return out
}

func hubPeerExitCIDRs(caller *WGDevice, h *WGHub, peerID int64) []string {
	if h.BoundDeviceID == nil || *h.BoundDeviceID != caller.ID {
		return nil
	}
	return exitOwnedCIDRs(h, peerID)
}

func devicePublishedRoutes(d *WGDevice, h *WGHub, all []WGHub) []string {
	if d.AcceptRoutes == nil {
		legacy := egressAllowedExtra(d.EgressHubID, h, all)
		owned := exitOwnedCIDRs(h, d.ID)
		if len(owned) == 0 {
			return legacy
		}
		var out []string
		for _, c := range legacy {
			keep := true
			for _, own := range owned {
				if c == own {
					keep = false
					break
				}
			}
			if keep {
				out = append(out, c)
			}
		}
		return out
	}
	if !*d.AcceptRoutes {
		return nil
	}
	if h.RouteExits == nil {
		return publishedCIDRs(h)
	}
	var out []string
	for _, e := range h.RouteExits {
		if e.Enabled && e.DeviceID != d.ID {
			out = append(out, e.CIDRs...)
		}
	}
	return out
}

func deviceRouteMTUs(d *WGDevice, h *WGHub) map[string]int {
	if d.AcceptRoutes == nil || !*d.AcceptRoutes {
		return nil
	}
	out := map[string]int{}
	for _, e := range h.RouteExits {
		if e.Enabled && e.DeviceID != d.ID && e.MTU > 0 {
			for _, c := range e.CIDRs {
				out[c] = e.MTU
			}
		}
	}
	return out
}

func normalizeRouteExits(h *WGHub, exits []WGRouteExit, devices []WGDevice, hubs []WGHub) ([]WGRouteExit, error) {
	out := make([]WGRouteExit, 0, len(exits))
	seen := map[string]bool{}
	for _, e := range exits {
		valid := false
		for _, d := range devices {
			if d.ID == e.DeviceID && d.SiteID == e.SiteID && d.HubID == h.ID && d.RemovedAt == nil && d.Pubkey != "" {
				valid = true
			}
		}
		if !valid {
			return nil, fmt.Errorf("exit device must be a live registered member of the selected hub/site")
		}
		if len(e.CIDRs) == 0 {
			return nil, fmt.Errorf("exit CIDRs cannot be empty")
		}
		if e.MTU != 0 && (e.MTU < 576 || e.MTU > 9000) {
			return nil, fmt.Errorf("MTU must be 0 or 576..9000")
		}
		e.CIDRs = append([]string(nil), e.CIDRs...)
		for i, raw := range e.CIDRs {
			n, err := netip.ParsePrefix(strings.TrimSpace(raw))
			if err != nil || !n.Addr().Is4() {
				return nil, fmt.Errorf("invalid IPv4 CIDR %q", raw)
			}
			c := n.Masked().String()
			e.CIDRs[i] = c
			if e.Enabled && seen[c] {
				return nil, fmt.Errorf("CIDR %s already has an enabled exit", c)
			}
			if e.Enabled {
				seen[c] = true
			}
			if c == defaultRouteCIDR {
				return nil, fmt.Errorf("route exits currently support IPv4 host/subnet routes; retain the legacy egress mechanism for default routes")
			}
		}
		if err := validateAdvertisedRoutes(e.CIDRs, hubs); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (p *Plugin) validateRouteExits(h *WGHub, exits []WGRouteExit, hubs []WGHub) ([]WGRouteExit, error) {
	devices, err := p.listWGDevicesInHub(h.ID, 0)
	if err != nil {
		return nil, err
	}
	return normalizeRouteExits(h, exits, devices, hubs)
}

func (p *Plugin) updateDeviceAcceptRoutes(id int64, accept bool) error {
	res, err := p.DB.Exec(`UPDATE wg_devices SET accept_routes=$2, egress_hub_id=NULL WHERE id=$1 AND removed_at IS NULL`, id, accept)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// JSON bytes participate in hub peer revisions even when only its own routes change.
func routeExitsRevision(h *WGHub) string { b, _ := json.Marshal(h.RouteExits); return string(b) }

type WGRouteSetting struct {
	CIDR string `json:"cidr"`
	MTU  int    `json:"mtu"`
}

func deviceRouteSettings(d *WGDevice, h *WGHub) []WGRouteSetting {
	m := deviceRouteMTUs(d, h)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]WGRouteSetting, 0, len(keys))
	for _, k := range keys {
		out = append(out, WGRouteSetting{CIDR: k, MTU: m[k]})
	}
	return out
}

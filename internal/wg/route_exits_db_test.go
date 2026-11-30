package wg

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
)

// Runs against a real PostgreSQL connection, but every mutable table is a
// session-local temporary fixture. Apply scripts/migrate/wg-schema.sql to a
// disposable test database first; no existing policy rows are read or modified.
func TestRouteExitDBIntegration(t *testing.T) {
	dsn := os.Getenv("WG_ROUTE_TEST_DSN")
	if dsn == "" {
		t.Skip("WG_ROUTE_TEST_DSN is not configured")
	}
	// Constrain every connection, including any reconnect, to pg_temp. A lost
	// temporary session must fail rather than fall through to public tables.
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal("invalid integration DSN")
		}
		q := u.Query()
		q.Set("search_path", "pg_temp")
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=pg_temp"
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, name := range []string{"wg_hubs", "wg_devices", "wg_sites", "wg_hub_links"} {
		if _, err = db.Exec("CREATE TEMP TABLE " + name + " (LIKE public." + name + " INCLUDING DEFAULTS)"); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO pg_temp.wg_hubs (id,slug,label,pubkey,endpoint,wg_ip,mesh_cidr,bound_device_id) VALUES (2,'test-hub','Test hub','hub-key','192.0.2.1:51820','10.88.0.1','10.88.0.0/24',1)`,
		`INSERT INTO pg_temp.wg_devices (id,device_id,hub_id,site_id,d_index,device_ip,pubkey,token_hash) VALUES (1,'test-hub-device',2,10,1,'10.88.0.1','hub-key','test-token-1'), (24,'test-client',2,20,24,'10.88.0.24','client-key','test-token-2')`,
		`INSERT INTO pg_temp.wg_sites (id,slug,s_index,hub_id) VALUES (10,'test-exit-site',0,2),(20,'test-client-site',1,2)`,
	} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	p := &Plugin{DB: db}
	if err := p.ensureEgressColumns(); err != nil {
		t.Fatal(err)
	}
	h, err := p.getWGHubByID(2)
	if err != nil || h == nil {
		t.Fatal("test hub fixture missing", err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PUT("/hubs/:id", p.handleAdminWGHubUpdate)
	r.PUT("/devices/:id", p.handleAdminWGDeviceUpdate)
	request := func(path string, body any, want int) {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		req := httptest.NewRequest("PUT", path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: HTTP %d: %s", path, w.Code, w.Body.String())
		}
	}
	exits := []WGRouteExit{{SiteID: 10, DeviceID: 1, CIDRs: []string{"8.8.8.8/32", "9.9.9.9/32"}, Enabled: true, MTU: 1280}}
	request("/hubs/2", map[string]any{"route_exits": exits}, 200)
	h, err = p.getWGHubByID(2)
	if err != nil || len(h.RouteExits) != 1 || len(h.RouteExits[0].CIDRs) != 2 {
		t.Fatal("route JSON persistence failed", err)
	}
	request("/devices/24", map[string]any{"accept_routes": true}, 200)
	dev, err := p.getWGDeviceByID(24)
	if err != nil {
		t.Fatal(err)
	}
	response, err := p.buildPeerListResponse(dev, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.RouteSettings) != 2 {
		t.Fatalf("missing MTU metadata: %+v", response.RouteSettings)
	}
	found := false
	for _, peer := range response.Peers {
		if peer.Pubkey == h.Pubkey {
			found = peer.AllowRelatedICMP
			for _, c := range peer.AllowedExtra {
				if c == "8.8.8.8/32" {
					goto accepted
				}
			}
		}
	}
	t.Fatal("accepted prefix missing")
accepted:
	if !found {
		t.Fatal("gateway diagnostics not enabled")
	}
	request("/devices/24", map[string]any{"accept_routes": false}, 200)
	dev, _ = p.getWGDeviceByID(24)
	if len(devicePublishedRoutes(dev, h, nil)) != 0 {
		t.Fatal("disabled device still gets exits")
	}
	// The previous administrative API must still be able to enter legacy mode.
	request("/devices/24", map[string]any{"egress_hub_id": 2}, 200)
	dev, _ = p.getWGDeviceByID(24)
	if dev.AcceptRoutes != nil || dev.EgressHubID == nil {
		t.Fatal("legacy API did not clear explicit acceptance mode")
	}
	request("/devices/24", map[string]any{}, 400)
	exits[0].SiteID = 20
	request("/hubs/2", map[string]any{"label": h.Label, "endpoint": h.Endpoint, "route_exits": exits}, 400)
	t.Log("real PostgreSQL temporary tables: hub API, device on/off, peer generation, legacy API and invalid-site rejection passed")
}

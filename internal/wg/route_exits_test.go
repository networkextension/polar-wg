package wg

import (
	"reflect"
	"testing"
)

func TestRouteExitPublication(t *testing.T) {
	yes, no := true, false
	self := int64(1)
	h := WGHub{ID: 1, MeshCIDR: "10.88.0.0/24", BoundDeviceID: &self, RouteExits: []WGRouteExit{
		{SiteID: 1, DeviceID: 1, CIDRs: []string{"8.8.8.8/32"}, Enabled: true, MTU: 1280},
		{SiteID: 2, DeviceID: 2, CIDRs: []string{"192.168.22.0/24"}, Enabled: true},
		{SiteID: 2, DeviceID: 2, CIDRs: []string{"9.9.9.9/32"}, Enabled: false},
	}}
	d := WGDevice{ID: 24, AcceptRoutes: &yes}
	if got := devicePublishedRoutes(&d, &h, nil); !reflect.DeepEqual(got, []string{"8.8.8.8/32", "192.168.22.0/24"}) {
		t.Fatal(got)
	}
	if got := deviceRouteMTUs(&d, &h); got["8.8.8.8/32"] != 1280 {
		t.Fatal(got)
	}
	d.ID = 2
	if got := devicePublishedRoutes(&d, &h, nil); !reflect.DeepEqual(got, []string{"8.8.8.8/32"}) {
		t.Fatal("exit loops back", got)
	}
	d.AcceptRoutes = &no
	if len(devicePublishedRoutes(&d, &h, nil)) != 0 || len(deviceRouteMTUs(&d, &h)) != 0 {
		t.Fatal("disabled device receives routes")
	}
	if len(hubPeerExitCIDRs(&d, &h, 2)) != 0 {
		t.Fatal("spoke got an exit peer route")
	}
	d.ID = 1
	if len(hubPeerExitCIDRs(&d, &h, 2)) != 1 {
		t.Fatal("hub did not get next-hop peer routes")
	}
	h.RouteExits = []WGRouteExit{}
	if len(publishedCIDRs(&h)) != 0 {
		t.Fatal("withdrawal resurrected legacy routes")
	}
}

func TestRouteExitValidation(t *testing.T) {
	self := int64(1)
	h := WGHub{ID: 1, MeshCIDR: "10.88.0.0/24", BoundDeviceID: &self}
	ds := []WGDevice{{ID: 1, HubID: 1, SiteID: 10, Pubkey: "hub"}, {ID: 2, HubID: 1, SiteID: 20, Pubkey: "exit"}}
	good := []WGRouteExit{{SiteID: 20, DeviceID: 2, CIDRs: []string{"192.168.22.7/24"}, Enabled: true}}
	got, err := normalizeRouteExits(&h, good, ds, []WGHub{h})
	if err != nil || got[0].CIDRs[0] != "192.168.22.0/24" {
		t.Fatal(got, err)
	}
	cases := [][]WGRouteExit{
		{{SiteID: 10, DeviceID: 1, CIDRs: []string{"0.0.0.0/0"}, Enabled: true}},
		{{SiteID: 10, DeviceID: 2, CIDRs: []string{"8.8.8.8/32"}, Enabled: true}},
		{{SiteID: 20, DeviceID: 2, CIDRs: []string{"10.88.0.1/32"}, Enabled: true}},
		{{SiteID: 20, DeviceID: 2, CIDRs: []string{"0.0.0.0/0"}, Enabled: true}},
		{{SiteID: 20, DeviceID: 2, CIDRs: []string{"8.8.8.8/32", "8.8.8.8/32"}, Enabled: true}},
		{{SiteID: 20, DeviceID: 2, CIDRs: []string{"bad"}, Enabled: true}},
		{{SiteID: 20, DeviceID: 2, CIDRs: []string{"8.8.8.8/32"}, Enabled: true, MTU: 1}},
	}
	for _, c := range cases {
		if _, err := normalizeRouteExits(&h, c, ds, []WGHub{h}); err == nil {
			t.Fatalf("accepted invalid exits: %+v", c)
		}
	}
}

func TestLegacyEgressIsNotExpandedByNewExitPublication(t *testing.T) {
	id := int64(2)
	h := WGHub{ID: id, AdvertisedRoutes: []string{"192.168.11.0/24"}, RouteExits: []WGRouteExit{{DeviceID: 1, Enabled: true, CIDRs: []string{"8.8.8.8/32"}}}}
	d := WGDevice{ID: 24, EgressHubID: &id}
	if got := devicePublishedRoutes(&d, &h, nil); !reflect.DeepEqual(got, []string{"192.168.11.0/24"}) {
		t.Fatal("legacy behavior changed", got)
	}
}

func TestLegacyExitDoesNotRouteOwnedPrefixBackToHub(t *testing.T) {
	id := int64(2)
	h := WGHub{ID: id, AdvertisedRoutes: []string{"192.168.11.0/24", "8.8.8.8/32"}, RouteExits: []WGRouteExit{{DeviceID: 24, CIDRs: []string{"8.8.8.8/32"}, Enabled: true}}}
	d := WGDevice{ID: 24, EgressHubID: &id}
	if got := devicePublishedRoutes(&d, &h, nil); !reflect.DeepEqual(got, []string{"192.168.11.0/24"}) {
		t.Fatal(got)
	}
}

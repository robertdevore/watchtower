package main

import (
	"fmt"
	"net/netip"
	"testing"
)

func TestDiscoveryScope(t *testing.T) {
	links := []discoveryLink{{"en-test", "192.168.10.20", "192.168.10.0/24"}}
	for _, test := range []struct {
		name, subnet string
		valid        bool
	}{
		{"en-test", "192.168.10.0/24", true},
		{"en-test", "192.168.10.128/25", true},
		{"other", "192.168.10.0/24", false},
		{"en-test", "192.168.10.5/24", false},
		{"en-test", "192.168.0.0/16", false},
		{"en-test", "192.168.11.0/24", false},
		{"en-test", "8.8.8.0/24", false},
	} {
		address, err := scopeAddress(links, test.name, netip.MustParsePrefix(test.subnet))
		if (err == nil) != test.valid || test.valid && address.String() != links[0].Address {
			t.Errorf("%s %s returned %v, %v", test.name, test.subnet, address, err)
		}
	}
}

func TestDiscoveryMatchesCurrentProbeAndSender(t *testing.T) {
	const id = "urn:uuid:probe-fixture"
	const endpoint = "http://192.168.10.7/onvif/device"
	sender := netip.MustParseAddr("192.168.10.7")
	scope := netip.MustParsePrefix("192.168.10.0/24")
	packet := func(relates, action, addresses string) []byte {
		return []byte(fmt.Sprintf(`<s:Envelope xmlns:s="%s" xmlns:a="%s" xmlns:d="%s"><s:Header><a:RelatesTo>%s</a:RelatesTo><a:Action>%s</a:Action></s:Header><s:Body><d:ProbeMatches><d:ProbeMatch><d:XAddrs>%s</d:XAddrs></d:ProbeMatch></d:ProbeMatches></s:Body></s:Envelope>`,
			soapSpace, addressingSpace, discoverySpace, relates, action, addresses))
	}
	action := discoverySpace + "/ProbeMatches"
	matches := parseProbeMatches(packet(id, action, endpoint+" "+endpoint+" http://192.168.10.8/service http://camera.local/service http://user@192.168.10.7/service http://192.168.10.7/service?secret=abc http://192.168.10.7:65536/service"), id, sender, scope)
	if len(matches) != 1 || matches[0].Endpoint != endpoint || matches[0].Address != sender.String() {
		t.Fatalf("unexpected candidates: %+v", matches)
	}
	for _, data := range [][]byte{packet("earlier", action, endpoint), packet(id, discoverySpace+"/Hello", endpoint), []byte("<invalid")} {
		if matches := parseProbeMatches(data, id, sender, scope); len(matches) != 0 {
			t.Fatalf("unexpected candidates: %+v", matches)
		}
	}
	if matches := parseProbeMatches(packet(id, action, endpoint), id, sender, netip.MustParsePrefix("192.168.11.0/24")); len(matches) != 0 {
		t.Fatalf("accepted reply outside the selected subnet: %+v", matches)
	}
}

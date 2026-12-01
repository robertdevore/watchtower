package main

import (
	"crypto/rand"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const discoverySpace = "http://schemas.xmlsoap.org/ws/2005/04/discovery"
const addressingSpace = "http://schemas.xmlsoap.org/ws/2004/08/addressing"
const soapSpace = "http://www.w3.org/2003/05/soap-envelope"

type discoveryCandidate struct {
	Address  string `json:"address"`
	Endpoint string `json:"endpoint"`
}

type discoveryLink struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	Subnet    string `json:"subnet"`
}

func discoveryLinks() ([]discoveryLink, error) {
	links := []discoveryLink{}
	interfaces, err := net.Interfaces()
	if err != nil {
		return links, err
	}
	for _, iface := range interfaces {
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast ||
			iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() {
				continue
			}
			links = append(links, discoveryLink{iface.Name, prefix.Addr().String(), prefix.Masked().String()})
		}
	}
	return links, nil
}

func scopeAddress(links []discoveryLink, name string, scope netip.Prefix) (netip.Addr, error) {
	if !scope.IsValid() || !scope.Addr().Is4() || !scope.Addr().IsPrivate() ||
		scope != scope.Masked() || scope.Bits() < 16 || scope.Bits() > 30 {
		return netip.Addr{}, errors.New("use a canonical private IPv4 subnet from /16 through /30")
	}
	for _, link := range links {
		assigned := netip.MustParsePrefix(link.Subnet)
		if name == link.Interface && scope.Bits() >= assigned.Bits() && assigned.Contains(scope.Addr()) {
			return netip.MustParseAddr(link.Address), nil
		}
	}
	return netip.Addr{}, errors.New("scope is outside the selected interface's directly connected private network")
}

func probeID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	random[6] = random[6]&0x0f | 0x40
	random[8] = random[8]&0x3f | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", random[:4], random[4:6], random[6:8], random[8:10], random[10:]), nil
}

func probeXML(id string) string {
	return fmt.Sprintf(`<s:Envelope xmlns:s="%s" xmlns:a="%s" xmlns:d="%s" xmlns:dn="http://www.onvif.org/ver10/network/wsdl"><s:Header><a:MessageID>%s</a:MessageID><a:To>urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To><a:Action>%s/Probe</a:Action></s:Header><s:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></s:Body></s:Envelope>`, soapSpace, addressingSpace, discoverySpace, id, discoverySpace)
}

func parseProbeMatches(data []byte, id string, sender netip.Addr, scope netip.Prefix) []discoveryCandidate {
	if len(data) > 16384 || !scope.Contains(sender) || !sender.IsPrivate() || !sender.Is4() {
		return nil
	}
	var envelope struct {
		XMLName xml.Name `xml:"http://www.w3.org/2003/05/soap-envelope Envelope"`
		Header  struct {
			RelatesTo string `xml:"http://schemas.xmlsoap.org/ws/2004/08/addressing RelatesTo"`
			Action    string `xml:"http://schemas.xmlsoap.org/ws/2004/08/addressing Action"`
		} `xml:"http://www.w3.org/2003/05/soap-envelope Header"`
		Body struct {
			Matches struct {
				Match []struct {
					Addresses string `xml:"http://schemas.xmlsoap.org/ws/2005/04/discovery XAddrs"`
				} `xml:"http://schemas.xmlsoap.org/ws/2005/04/discovery ProbeMatch"`
			} `xml:"http://schemas.xmlsoap.org/ws/2005/04/discovery ProbeMatches"`
		} `xml:"http://www.w3.org/2003/05/soap-envelope Body"`
	}
	if err := xml.Unmarshal(data, &envelope); err != nil || strings.TrimSpace(envelope.Header.RelatesTo) != id ||
		strings.TrimSpace(envelope.Header.Action) != discoverySpace+"/ProbeMatches" {
		return nil
	}
	candidates := []discoveryCandidate{}
	seen := map[string]bool{}
	for _, match := range envelope.Body.Matches.Match {
		for _, address := range strings.Fields(match.Addresses) {
			if len(candidates) == 24 {
				return candidates
			}
			if len(address) > 1024 || seen[address] {
				continue
			}
			endpoint, err := url.Parse(address)
			if err != nil || !authorizedLocalURL(endpoint, "http", "https") ||
				endpoint.Hostname() != sender.String() || endpoint.Path == "" {
				continue
			}
			seen[address] = true
			candidates = append(candidates, discoveryCandidate{sender.String(), address})
		}
	}
	return candidates
}

func discoverCameras(name, cidr string) ([]discoveryCandidate, error) {
	scope, err := netip.ParsePrefix(cidr)
	if err != nil {
		return nil, errors.New("invalid IPv4 subnet")
	}
	links, err := discoveryLinks()
	if err != nil {
		return nil, err
	}
	address, err := scopeAddress(links, name, scope)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(address, 0)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil, err
	}
	var socketErr error
	err = raw.Control(func(fd uintptr) {
		socketErr = unix.SetsockoptInet4Addr(int(fd), unix.IPPROTO_IP, unix.IP_MULTICAST_IF, address.As4())
		if socketErr == nil {
			socketErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MULTICAST_TTL, 1)
		}
	})
	if err != nil || socketErr != nil {
		return nil, errors.New("could not bind multicast to the selected interface")
	}
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return nil, err
	}
	id, err := probeID()
	if err != nil {
		return nil, err
	}
	target := netip.MustParseAddrPort("239.255.255.250:3702")
	if _, err := conn.WriteToUDPAddrPort([]byte(probeXML(id)), target); err != nil {
		return nil, errors.New("camera discovery probe could not be sent")
	}
	buffer := make([]byte, 16385)
	results := []discoveryCandidate{}
	seen := map[string]bool{}
	for packets := 0; packets < 128 && len(results) < 24; packets++ {
		n, peer, err := conn.ReadFromUDPAddrPort(buffer)
		if err != nil {
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				break
			}
			return nil, errors.New("camera discovery response could not be read")
		}
		for _, candidate := range parseProbeMatches(buffer[:n], id, peer.Addr(), scope) {
			if !seen[candidate.Endpoint] {
				seen[candidate.Endpoint] = true
				results = append(results, candidate)
			}
			if len(results) == 24 {
				break
			}
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Endpoint < results[j].Endpoint })
	return results, nil
}

func discoveryCommand(args []string) error {
	if len(args) == 1 && args[0] == "interfaces" {
		links, err := discoveryLinks()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(links)
	}
	if len(args) != 4 || args[0] != "probe" || args[3] != "--confirm" {
		return errors.New("authorized discovery requires an interface, subnet and --confirm")
	}
	matches, err := discoverCameras(args[1], args[2])
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(matches)
}

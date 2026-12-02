package main

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/skip2/go-qrcode"
)

var pairingTicketPattern = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")
var pairingHostnamePattern = regexp.MustCompile("^[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$")

func pairingAddress(value string) (string, bool) {
	address, err := url.Parse(value)
	if err != nil || len(value) > 253 || address.Scheme != "https" || address.User != nil ||
		address.RawQuery != "" || address.ForceQuery || strings.Contains(value, "#") ||
		(address.EscapedPath() != "" && address.EscapedPath() != "/") {
		return "", false
	}
	host := address.Hostname()
	if strings.Contains(host, ":") && !strings.HasPrefix(address.Host, "[") {
		return "", false
	}
	if net.ParseIP(host) == nil && !pairingHostnamePattern.MatchString(host) {
		return "", false
	}
	port := address.Port()
	if port == "" {
		if strings.HasSuffix(address.Host, ":") {
			return "", false
		}
	} else if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return "", false
	}
	return "https://" + address.Host, true
}

func pairingCode(certificatePath string, input io.Reader, output io.Writer) error {
	var request struct {
		Address string `json:"address"`
		Ticket  string `json:"ticket"`
	}
	decoder := json.NewDecoder(io.LimitReader(input, 2048))
	if decoder.Decode(&request) != nil || !pairingTicketPattern.MatchString(request.Ticket) {
		return errors.New("invalid pairing request")
	}
	address, valid := pairingAddress(request.Address)
	if !valid {
		return json.NewEncoder(output).Encode(map[string]string{"error": "invalid_pairing_address"})
	}
	file, err := os.Open(certificatePath)
	if err != nil {
		return errors.New("gateway certificate unavailable")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16384))
	block, _ := pem.Decode(data)
	if err != nil || block == nil || block.Type != "CERTIFICATE" {
		return errors.New("gateway certificate unavailable")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return errors.New("gateway certificate unavailable")
	}
	digest := sha256.Sum256(cert.Raw)
	fingerprint := hex.EncodeToString(digest[:])
	payload := strings.Join([]string{"watchtower-pair:v1", address, fingerprint, request.Ticket}, "\n")
	png, err := qrcode.Encode(payload, qrcode.Medium, 360)
	if err != nil {
		return errors.New("could not encode pairing code")
	}
	return json.NewEncoder(output).Encode(map[string]string{"png": base64.StdEncoding.EncodeToString(png)})
}

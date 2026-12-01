package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/icholy/digest"
)

type cameraDigestTransport struct {
	endpoint string
	client   *digest.Transport
}

func newCameraDigestTransport(endpoint *url.URL, login cameraLogin, base *http.Transport) cameraDigestTransport {
	return cameraDigestTransport{
		endpoint: endpoint.String(),
		client: &digest.Transport{
			Username:      login.Username,
			Password:      login.Password,
			Transport:     cameraDigestChallengeTransport{base},
			FindChallenge: cameraDigestChallenge,
		},
	}
}

func (t cameraDigestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != t.endpoint || (req.Host != "" && req.Host != req.URL.Host) {
		return nil, errors.New("camera request left its approved endpoint")
	}
	if req.Method != http.MethodGet || (req.Body != nil && req.Body != http.NoBody) {
		return nil, errors.New("camera Digest requests require a bodyless GET")
	}
	out := req.Clone(req.Context())
	out.Header.Del("Authorization")
	return t.client.RoundTrip(out)
}

type cameraDigestChallengeTransport struct {
	*http.Transport
}

func (t cameraDigestChallengeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.Transport.RoundTrip(req)
	if err == nil && res.StatusCode == http.StatusUnauthorized {
		// Only the challenge headers are needed. A camera may keep sending a
		// response body indefinitely, and the Digest transport would drain it.
		res.Body.Close()
		res.Body = http.NoBody
		res.ContentLength = 0
	}
	return res, err
}

func cameraDigestChallenge(header http.Header) (*digest.Challenge, error) {
	var selected *digest.Challenge
	strongest := 0
	for _, value := range header.Values("WWW-Authenticate") {
		challenge, err := digest.ParseChallenge(value)
		if err != nil || !cleanText(challenge.Nonce, 512) || !cleanText(challenge.Realm, 512) ||
			(challenge.Opaque != "" && !cleanText(challenge.Opaque, 512)) {
			continue
		}
		challenge.Algorithm = strings.ToUpper(challenge.Algorithm)
		strength := 0
		switch challenge.Algorithm {
		case "", "MD5":
			strength = 1
		case "SHA-256":
			strength = 2
		case "SHA-512-256":
			strength = 3
		}
		for i, qop := range challenge.QOP {
			challenge.QOP[i] = strings.TrimSpace(qop)
		}
		if strength > strongest && digest.CanDigest(challenge) {
			selected, strongest = challenge, strength
		}
	}
	if selected == nil {
		return nil, digest.ErrNoChallenge
	}
	return selected, nil
}

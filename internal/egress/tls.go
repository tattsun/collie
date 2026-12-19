package egress

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/cryptobyte"
)

// A tunnel to a host allowed by name carries only TLS, to that name (one
// to an address on the list, anything: that is where the bytes go
// whatever they say). Collie can't
// see inside the encryption, but the first message a client sends, its
// ClientHello, is in the clear and names the server it wants (SNI): the
// name a shared front (a CDN, Google's) picks the site by. So the proxy
// reads it before anything goes on, and lets the tunnel carry on only
// when it asks for the host the tunnel was opened to and doesn't hide the
// name it really asks for (Encrypted Client Hello). Without that, a
// tunnel to an allowed name could reach any other site behind the same
// front ("domain fronting"), and plain HTTP through it any Host there.
//
// A server may answer with a HelloRetryRequest; the client then sends a
// second ClientHello, which is checked the same way. After the server's
// hello, the bytes flow as they come.

const (
	recHandshake  = 22
	recCCS        = 20
	recAlert      = 21
	recAppData    = 23
	maxRecord     = 16384 + 256 // a plaintext record, with room to spare
	maxHelloBytes = 64 << 10    // a ClientHello, however many records it takes
)

// Extensions that hide the server's real name: Encrypted Client Hello and
// its drafts, and the encrypted SNI before it.
var hidingExtensions = map[uint16]bool{
	0xfe0d: true, 0xfe0c: true, 0xfe0b: true, 0xfe0a: true, 0xfe09: true, 0xfe08: true,
	0xffce: true,
}

// helloRetryRandom is the random of a ServerHello that is a
// HelloRetryRequest (RFC 8446 4.1.3).
var helloRetryRandom = []byte{
	0xcf, 0x21, 0xad, 0x74, 0xe5, 0x9a, 0x61, 0x11, 0xbe, 0x1d, 0x8c, 0x02, 0x1e, 0x65, 0xb8, 0x91,
	0xc2, 0xa2, 0x11, 0x16, 0x7a, 0xbb, 0x8c, 0x5e, 0x07, 0x9e, 0x09, 0xe2, 0xc8, 0xa8, 0x33, 0x9c,
}

// Why a tunnel's first bytes were refused.
var (
	errNotTLS     = errors.New("not TLS")
	errPlainHTTP  = errors.New("plain HTTP")
	errBadHello   = errors.New("a malformed TLS hello")
	errOtherName  = errors.New("TLS for another name")
	errNoName     = errors.New("TLS without a server name")
	errHiddenName = errors.New("TLS with an encrypted server name")
)

// readRecord reads one TLS record: its type, and the record as it came.
func readRecord(br *bufio.Reader) (byte, []byte, error) {
	hdr, err := br.Peek(5)
	if err != nil {
		return 0, nil, err
	}
	n := int(hdr[3])<<8 | int(hdr[4])
	if hdr[1] != 3 || n == 0 || n > maxRecord {
		return hdr[0], nil, errNotTLS
	}
	rec := make([]byte, 5+n)
	if _, err := io.ReadFull(br, rec); err != nil {
		return hdr[0], nil, err
	}
	return rec[0], rec, nil
}

// readHandshake reads handshake records until one whole handshake message
// is in. It returns the records as they came and the message; with exact
// (a client's hello), the records must hold that message and nothing
// more.
func readHandshake(br *bufio.Reader, exact bool) (raw, msg []byte, err error) {
	var buf []byte
	for {
		typ, rec, err := readRecord(br)
		if err != nil {
			return raw, nil, err
		}
		raw = append(raw, rec...)
		if typ != recHandshake {
			return raw, nil, errNotTLS
		}
		buf = append(buf, rec[5:]...)
		if len(buf) >= 4 {
			n := int(buf[1])<<16 | int(buf[2])<<8 | int(buf[3])
			if 4+n > maxHelloBytes {
				return raw, nil, errBadHello
			}
			if len(buf) >= 4+n {
				if exact && len(buf) != 4+n {
					return raw, nil, errBadHello
				}
				return raw, buf[:4+n], nil
			}
		}
		if len(raw) > maxHelloBytes {
			return raw, nil, errBadHello
		}
	}
}

// helloName reads a ClientHello message: the server name it asks for (""
// if none). It is strict, so that what it reads is what any server reads:
// every length must add up, no extension may come twice, and one that
// hides the name is refused.
func helloName(msg []byte) (string, error) {
	s := cryptobyte.String(msg)
	var typ uint8
	var body cryptobyte.String
	if !s.ReadUint8(&typ) || typ != 1 || !s.ReadUint24LengthPrefixed(&body) || !s.Empty() {
		return "", errBadHello
	}
	var vers uint16
	var random, sessionID, suites, compression []byte
	if !body.ReadUint16(&vers) || !body.ReadBytes(&random, 32) ||
		!body.ReadUint8LengthPrefixed((*cryptobyte.String)(&sessionID)) ||
		!body.ReadUint16LengthPrefixed((*cryptobyte.String)(&suites)) ||
		!body.ReadUint8LengthPrefixed((*cryptobyte.String)(&compression)) {
		return "", errBadHello
	}
	if vers < 0x0301 || len(sessionID) > 32 || len(suites) == 0 || len(suites)%2 != 0 || len(compression) == 0 {
		return "", errBadHello
	}
	if body.Empty() {
		return "", nil // no extensions (an old client): no name
	}
	var exts cryptobyte.String
	if !body.ReadUint16LengthPrefixed(&exts) || !body.Empty() {
		return "", errBadHello
	}
	seen := map[uint16]bool{}
	name := ""
	for !exts.Empty() {
		var et uint16
		var data cryptobyte.String
		if !exts.ReadUint16(&et) || !exts.ReadUint16LengthPrefixed(&data) {
			return "", errBadHello
		}
		if seen[et] {
			return "", errBadHello
		}
		seen[et] = true
		if hidingExtensions[et] {
			return "", errHiddenName
		}
		if et != 0 { // server_name
			continue
		}
		var list cryptobyte.String
		if !data.ReadUint16LengthPrefixed(&list) || !data.Empty() || list.Empty() {
			return "", errBadHello
		}
		for !list.Empty() {
			var nt uint8
			var host []byte
			if !list.ReadUint8(&nt) || !list.ReadUint16LengthPrefixed((*cryptobyte.String)(&host)) {
				return "", errBadHello
			}
			// One name, of the only type there is (host_name).
			if nt != 0 || name != "" || len(host) == 0 {
				return "", errBadHello
			}
			h := strings.ToLower(string(host))
			if !validHost(h) {
				return "", errBadHello
			}
			name = h
		}
	}
	return name, nil
}

// checkHello reads a client's hello and says whether it may go to t, a
// host allowed by name.
func checkHello(br *bufio.Reader, t target) (raw []byte, err error) {
	first, err := br.Peek(1)
	if err != nil {
		return nil, err
	}
	if first[0] != recHandshake {
		if looksLikeHTTP(br) {
			return nil, errPlainHTTP
		}
		return nil, errNotTLS
	}
	raw, msg, err := readHandshake(br, true)
	if err != nil {
		return raw, err
	}
	name, err := helloName(msg)
	if err != nil {
		return raw, err
	}
	switch {
	case name == "":
		return raw, errNoName
	case name != t.host:
		return raw, errOtherName
	}
	return raw, nil
}

// looksLikeHTTP: the client's first bytes are an HTTP request line.
func looksLikeHTTP(br *bufio.Reader) bool {
	b, _ := br.Peek(8)
	i := bytes.IndexByte(b, ' ')
	if i < 3 {
		return false
	}
	for _, c := range b[:i] {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

// serverHello reads the server's first handshake message, which is a
// ServerHello unless something went wrong: it returns what it read, and
// whether that is a HelloRetryRequest. What isn't a hello (an alert) just
// ends the look.
func serverHello(br *bufio.Reader) (raw []byte, retry bool, err error) {
	first, err := br.Peek(1)
	if err != nil {
		return nil, false, err
	}
	if first[0] != recHandshake {
		return nil, false, nil
	}
	raw, msg, err := readHandshake(br, false)
	if err != nil {
		return raw, false, err
	}
	// type 2, length (3), version (2), random (32)
	return raw, len(msg) >= 4+2+32 && msg[0] == 2 && bytes.Equal(msg[6:38], helloRetryRandom), nil
}

// secondHello reads what a client sends after a HelloRetryRequest up to
// and including its second ClientHello (a ChangeCipherSpec, early data the
// server skips), which must ask for the same as the first.
func secondHello(br *bufio.Reader, t target) (raw []byte, err error) {
	for {
		first, err := br.Peek(1)
		if err != nil {
			return raw, err
		}
		if first[0] == recHandshake {
			hello, err := checkHello(br, t)
			return append(raw, hello...), err
		}
		typ, rec, err := readRecord(br)
		if err != nil {
			return raw, err
		}
		if typ != recCCS && typ != recAppData {
			return raw, errBadHello
		}
		raw = append(raw, rec...)
		if len(raw) > maxHelloBytes {
			return raw, errBadHello
		}
	}
}

// alertFor is the TLS alert a refused hello gets.
func alertFor(err error) []byte {
	desc := byte(49) // access_denied
	switch err {
	case errOtherName, errNoName:
		desc = 112 // unrecognized_name
	case errBadHello:
		desc = 50 // decode_error
	}
	return []byte{recAlert, 3, 3, 0, 2, 2, desc}
}

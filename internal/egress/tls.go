package egress

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"

	"golang.org/x/crypto/cryptobyte"
)

// A tunnel to a host allowed by name carries only TLS, to that name.
// Collie can't see inside the encryption, but the first message a client
// sends, its ClientHello, is in the clear and names the server it wants
// (SNI): the name a shared front (a CDN) picks the site by. So the proxy
// reads it before anything goes on, and lets the tunnel carry on only
// when it asks for the host the tunnel was opened to and doesn't hide the
// name it really asks for (Encrypted Client Hello). Without that, a
// tunnel to an allowed name could reach any other site behind the same
// front ("domain fronting"), and plain HTTP through it any Host there.
//
// A tunnel to a public address on the list is held to TLS too, for no
// name, the address, or a name the list allows: a shared front's address
// would otherwise open up every site behind it. One to a private address
// (a NAS or a database on the LAN, listed as such) carries anything.
//
// A server may answer with a HelloRetryRequest; the client then sends a
// second ClientHello, which is checked the same way. After the server's
// hello, the bytes flow as they come: what a request says inside the
// encryption is the server's matter (a front that passes requests on by
// their Host, as Google's does across its services, still can).

const (
	recHandshake  = 22
	recCCS        = 20
	recAlert      = 21
	recAppData    = 23
	maxRecord     = 16384 + 256 // a plaintext record, with room to spare
	maxHelloBytes = 16 << 10    // a ClientHello, however many records it takes (real ones are a few KB)
	// maxServerHello bounds what is read of the server's first records
	// (an older server may send its certificates in the same record).
	maxServerHello = 4 * maxRecord
)

// Extensions that hide the server's real name: Encrypted Client Hello and
// its drafts, and the encrypted SNI before it. (Chromium offers a decoy
// one, "GREASE", that looks the same by design: it has to be turned off,
// as Collie's browser policy does: see the sandbox.)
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
	errNoHello    = errors.New("no TLS hello in time")
)

// Why a tunnel ended during its handshake for reasons of its own (it
// wasn't refused).
var (
	errServerHello = errors.New("no usable hello from the server")
	errClientEnded = errors.New("the client gave up")
)

// helloRule is what a tunnel's TLS may ask for: the name it was opened to,
// or (opened to a public address, byAddr) no name, the address itself, or
// a name the list allows (nameOK).
type helloRule struct {
	t      target
	byAddr bool
	nameOK func(name string) bool
}

func (r helloRule) allows(name string) error {
	switch {
	case !r.byAddr && name == "":
		return errNoName
	case !r.byAddr && name != r.t.host:
		return errOtherName
	case r.byAddr && name != "" && name != r.t.host && (r.nameOK == nil || !r.nameOK(name)):
		return errOtherName
	}
	return nil
}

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
// is in, of at most limit bytes. It returns the records as they came and
// the message; with exact (a client's hello), the records must hold that
// message and nothing more.
func readHandshake(br *bufio.Reader, exact bool, limit int) (raw, msg []byte, err error) {
	for {
		typ, rec, err := readRecord(br)
		if err != nil {
			return raw, nil, err
		}
		if typ != recHandshake {
			return append(raw, rec...), nil, errNotTLS
		}
		raw = append(raw, rec...)
		msg = append(msg, rec[5:]...)
		if len(msg) > limit+maxRecord {
			return raw, nil, errBadHello
		}
		if len(msg) >= 4 {
			n := int(msg[1])<<16 | int(msg[2])<<8 | int(msg[3])
			if 4+n > limit {
				return raw, nil, errBadHello
			}
			if len(msg) >= 4+n {
				if exact && len(msg) != 4+n {
					return raw, nil, errBadHello
				}
				return raw, msg[:4+n], nil
			}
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
			// (An address as the name isn't what RFC 6066 allows, but
			// some clients send one; it names nothing else.)
			if a, err := netip.ParseAddr(h); err == nil && a.Zone() == "" {
				h = a.Unmap().String()
			} else if !validHost(h) {
				return "", errBadHello
			}
			name = h
		}
	}
	return name, nil
}

// checkHello reads a client's hello and says whether rule allows it; name
// is the server name it asked for.
func checkHello(br *bufio.Reader, rule helloRule) (raw []byte, name string, err error) {
	first, err := br.Peek(1)
	if err != nil {
		return nil, "", noHello(err)
	}
	if first[0] != recHandshake {
		if looksLikeHTTP(br) {
			return nil, "", errPlainHTTP
		}
		return nil, "", errNotTLS
	}
	raw, msg, err := readHandshake(br, true, maxHelloBytes)
	if err != nil {
		return raw, "", noHello(err)
	}
	if name, err = helloName(msg); err != nil {
		return raw, name, err
	}
	return raw, name, rule.allows(name)
}

// noHello: a client that sends nothing (or too little) in time is
// refused as one that doesn't send TLS (a protocol where the server
// speaks first, say).
func noHello(err error) error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errNoHello
	}
	return err
}

// looksLikeHTTP: the client's first bytes are an HTTP request line (after
// the empty lines servers skip).
func looksLikeHTTP(br *bufio.Reader) bool {
	b, _ := br.Peek(16)
	b = bytes.TrimLeft(b, "\r\n")
	if len(b) > 8 {
		b = b[:8]
	}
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
		return nil, false, errServerHello
	}
	if first[0] != recHandshake {
		return nil, false, nil
	}
	raw, msg, err := readHandshake(br, false, maxServerHello)
	if err != nil {
		return raw, false, errServerHello
	}
	// type 2, length (3), version (2), random (32)
	return raw, len(msg) >= 4+2+32 && msg[0] == 2 && bytes.Equal(msg[6:38], helloRetryRandom), nil
}

// secondHello reads what a client sends after a HelloRetryRequest up to
// and including its second ClientHello (a ChangeCipherSpec, early data the
// server skips), which rule must allow as it did the first.
func secondHello(br *bufio.Reader, rule helloRule) (raw []byte, name string, err error) {
	for {
		first, err := br.Peek(1)
		if err != nil {
			return raw, "", errClientEnded
		}
		if first[0] == recHandshake {
			hello, name, err := checkHello(br, rule)
			return append(raw, hello...), name, err
		}
		typ, rec, err := readRecord(br)
		if err != nil {
			return raw, "", errClientEnded
		}
		if typ == recAlert {
			return raw, "", errClientEnded
		}
		if typ != recCCS && typ != recAppData {
			return raw, "", errBadHello
		}
		raw = append(raw, rec...)
		if len(raw) > maxHelloBytes {
			return raw, "", errBadHello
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

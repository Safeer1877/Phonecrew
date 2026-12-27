package main

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// Two Phonecrews talk over TLS 1.3. No authority vouches for them: each has a
// key of its own, and they remember each other's when they are joined. From then
// on a computer with another key gets nowhere.

// identity is this computer's key.
type identity struct {
	id   string // the fingerprint of its public half, what the other side remembers
	cert tls.Certificate
}

// loadIdentity reads this computer's key, or makes one the first time.
func loadIdentity(path string) (identity, error) {
	var key ed25519.PrivateKey
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		block, _ := pem.Decode(data)
		if block == nil {
			return identity{}, errors.New(path + " is damaged: delete it, and join the computers again")
		}
		any, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return identity{}, err
		}
		var ok bool
		if key, ok = any.(ed25519.PrivateKey); !ok {
			return identity{}, errors.New(path + " holds another kind of key")
		}
	case errors.Is(err, os.ErrNotExist):
		if _, key, err = ed25519.GenerateKey(rand.Reader); err != nil {
			return identity{}, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return identity{}, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return identity{}, err
		}
		if err := writeFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
			return identity{}, err
		}
	default:
		return identity{}, err
	}
	// TLS wants the key in a certificate. Nobody reads what else is in it.
	form := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "phonecrew"},
		NotBefore: time.Unix(0, 0), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, form, form, key.Public(), key)
	if err != nil {
		return identity{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return identity{}, err
	}
	return identity{fingerprint(leaf), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}}, nil
}

func fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// tls is how this computer talks to another one. check gets the other side's
// fingerprint, which TLS has proven to be its own.
func (me identity) tls(check func(id string) error) *tls.Config {
	return &tls.Config{
		Certificates:           []tls.Certificate{me.cert},
		MinVersion:             tls.VersionTLS13,
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true,
		// No authority to ask: the fingerprint is checked instead.
		InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errors.New("the other computer did not say who it is")
			}
			return check(fingerprint(s.PeerCertificates[0]))
		},
	}
}

/* ---------- The code that joins two computers ---------- */

// A joinCode says where a computer is, and proves that a person who saw its
// page sent the other one there. It is short enough to type over: 16 letters and numbers.
type joinCode struct {
	at     netip.AddrPort
	secret [5]byte
}

// A Phonecrew that lets others in listens on the first of these ports that is free.
const (
	doorPort  = 8701
	doorPorts = 8
)

// Without I, L, O and U, which look like others.
var letters = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

var errBadCode = errors.New("this is not the code: it has 16 letters and numbers, look at it once more")

func (c joinCode) String() string {
	at := c.at.Addr().As4()
	raw := append(append(at[:], c.secret[:]...), byte(c.at.Port()-doorPort)<<5)
	raw[9] |= typo(raw)
	s := letters.EncodeToString(raw)
	return s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:]
}

// typo is 5 bits that notice nearly every slip while typing.
func typo(raw []byte) byte {
	sum := sha256.Sum256(append([]byte{raw[9] >> 5}, raw[:9]...))
	return sum[0] >> 3
}

func parseCode(text string) (joinCode, error) {
	text = strings.NewReplacer("O", "0", "I", "1", "L", "1", "U", "V", "-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(text)))
	raw, err := letters.DecodeString(text)
	if err != nil || len(text) != 16 || raw[9]&31 != typo(raw) {
		return joinCode{}, errBadCode
	}
	return joinCode{netip.AddrPortFrom(netip.AddrFrom4([4]byte(raw[:4])), doorPort+uint16(raw[9]>>5)), [5]byte(raw[4:9])}, nil
}

// proof shows that one side knows the secret, without telling it, and to which
// other computer it wants to talk. Somebody in between has other keys, so a
// proof that was meant for them is of no use anywhere else. The secret is short,
// so working out one guess is made slow and hungry for memory: by the time
// anybody found it, the code would long be void.
func (c joinCode) proof(side, main, guest string) string {
	key := argon2.IDKey(c.secret[:], []byte("phonecrew "+main+guest), 1, 64<<10, 4, 32)
	m := hmac.New(sha256.New, key)
	m.Write([]byte(side))
	return hex.EncodeToString(m.Sum(nil))
}

// Package netutil raccoglie gli strumenti di rete dell'host e del client:
// certificato TLS di sessione e pinning della sua impronta.
package netutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// CertValidity è la durata del certificato di sessione. L'host ne genera uno
// nuovo a ogni avvio; la durata serve solo a non farlo scadere a partita in
// corso.
const CertValidity = 30 * 24 * time.Hour

// fingerprintLen è la lunghezza di un'impronta: SHA-256 in base64url senza
// padding.
var fingerprintLen = base64.RawURLEncoding.EncodedLen(sha256.Size)

// ErrPinMismatch indica che il certificato presentato dall'host non ha
// l'impronta attesa: possibile attacco man-in-the-middle, oppure link di
// una sessione precedente.
var ErrPinMismatch = errors.New("il certificato dell'host non corrisponde all'impronta attesa")

// SessionCert è il certificato TLS autofirmato di una sessione di gioco,
// con la sua impronta da comunicare ai giocatori.
type SessionCert struct {
	Cert        tls.Certificate
	Fingerprint string
}

// NewSessionCert genera una chiave ECDSA P-256 e un certificato autofirmato.
// Il nome nel certificato non conta: il client verifica solo l'impronta.
func NewSessionCert(now time.Time) (SessionCert, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return SessionCert{}, fmt.Errorf("chiave del certificato: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return SessionCert{}, fmt.Errorf("seriale del certificato: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "gdr host"},
		NotBefore:             now.Add(-time.Hour), // tollera orologi un po' indietro
		NotAfter:              now.Add(CertValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return SessionCert{}, fmt.Errorf("certificato: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return SessionCert{}, fmt.Errorf("certificato: %w", err)
	}
	return SessionCert{
		Cert:        tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf},
		Fingerprint: Fingerprint(der),
	}, nil
}

// ServerConfig è la configurazione TLS dell'host: solo TLS 1.3.
func (s SessionCert) ServerConfig() *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{s.Cert},
		MinVersion:   tls.VersionTLS13,
	}
}

// Fingerprint è l'impronta di un certificato: SHA-256 della sua forma DER,
// in base64url senza padding (43 caratteri, adatta a un URL).
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// ParseFingerprint controlla la forma di un'impronta e la restituisce
// decodificata.
func ParseFingerprint(fp string) ([]byte, error) {
	if len(fp) != fingerprintLen {
		return nil, fmt.Errorf("impronta di %d caratteri, attesi %d", len(fp), fingerprintLen)
	}
	b, err := base64.RawURLEncoding.DecodeString(fp)
	if err != nil {
		return nil, fmt.Errorf("impronta non valida: %w", err)
	}
	return b, nil
}

// PinnedClientConfig è la configurazione TLS del client: accetta soltanto un
// certificato con l'impronta fp, senza autorità di certificazione né
// controllo del nome. Un certificato diverso fa fallire l'handshake con
// ErrPinMismatch.
func PinnedClientConfig(fp string) (*tls.Config, error) {
	want, err := ParseFingerprint(fp)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		// La verifica standard (catena e nome) è sostituita dal confronto
		// dell'impronta in VerifyConnection, che gira a ogni handshake.
		InsecureSkipVerify: true, //nolint:gosec // pinning in VerifyConnection
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return ErrPinMismatch
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare(sum[:], want) != 1 {
				return ErrPinMismatch
			}
			return nil
		},
	}, nil
}

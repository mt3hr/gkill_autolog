package gkillclient

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// newTransport は接続の作り方（証明書の確認・接続先のアドレス）を決めた http.Transport を作る。
func newTransport(opts Options) (*http.Transport, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()

	base, err := url.Parse(strings.TrimSpace(opts.BaseURL))
	if err != nil {
		return nil, i18n.Error("GKILL_BASE_URL_INVALID", "url", opts.BaseURL, "err", err)
	}

	switch {
	case opts.Insecure:
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	case strings.TrimSpace(opts.CertSHA256) != "":
		pin, err := parseFingerprint(opts.CertSHA256)
		if err != nil {
			return nil, err
		}
		transport.TLSClientConfig = pinnedTLSConfig(base.Hostname(), pin)
	}

	if len(opts.ResolvedAddrs) > 0 {
		transport.DialContext = dialResolved(base.Hostname(), opts.ResolvedAddrs)
	}
	return transport, nil
}

// parseFingerprint は証明書のフィンガープリント（SHA-256 の16進。コロン区切りも可）を読む。
func parseFingerprint(value string) ([]byte, error) {
	cleaned := strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(value))
	pin, err := hex.DecodeString(cleaned)
	if err != nil || len(pin) != sha256.Size {
		return nil, i18n.Error("GKILL_CERT_FINGERPRINT_INVALID")
	}
	return pin, nil
}

// pinnedTLSConfig は「通常の検証に通る」か「保存してあるフィンガープリントと完全に一致する」証明書だけを受け付ける設定を作る。
//
// InsecureSkipVerify は、標準の検証を止めて VerifyConnection で自分で行うために立てる。検証を省くわけではない。
// 決まりは gkill の Wear コンパニオン（GkillServerTrust.kt）と同じで、一致したときはホスト名の不一致も許す
// （自己署名の証明書を IP アドレスで使うことがあるため）。
func pinnedTLSConfig(host string, pin []byte) *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("no server certificate")
			}
			leaf := state.PeerCertificates[0]

			// ServerName は IP アドレスのとき空になるので、接続先の設定から取ったホスト名で確かめる。
			intermediates := x509.NewCertPool()
			for _, cert := range state.PeerCertificates[1:] {
				intermediates.AddCert(cert)
			}
			_, verifyErr := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: intermediates})
			if verifyErr == nil {
				return nil
			}

			actual := sha256.Sum256(leaf.Raw)
			if subtle.ConstantTimeCompare(actual[:], pin) == 1 {
				return nil
			}
			return &CertMismatchError{Actual: hex.EncodeToString(actual[:]), err: verifyErr}
		},
	}
}

// CertMismatchError は、サーバの証明書が通常の検証にも保存してあるフィンガープリントにも合わなかったこと。
type CertMismatchError struct {
	// Actual はサーバが出した証明書のフィンガープリント。
	Actual string
	err    error
}

func (e *CertMismatchError) Error() string {
	return i18n.M("GKILL_CERT_MISMATCH", "actual", e.Actual, "err", e.err)
}

func (e *CertMismatchError) Unwrap() error { return e.err }

// dialResolved は、host への接続だけ、渡されたアドレスへつなぐ DialContext を作る。
//
// CGO なしの Go は Android で名前解決ができない（/etc/resolv.conf が無い）。アプリが解決したアドレスを
// 受け取り、つなぐ先だけを差し替える。URL のホスト名は変えないので、SNI も証明書の確認も元の名前で行われる。
func dialResolved(host string, addrs []string) func(context.Context, string, string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		target, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(target, host) {
			return dialer.DialContext(ctx, network, address)
		}
		var failures []error
		for _, addr := range addrs {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr, port))
			if err == nil {
				return conn, nil
			}
			failures = append(failures, err)
		}
		return nil, errors.Join(failures...)
	}
}

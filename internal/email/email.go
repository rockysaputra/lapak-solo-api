// Package email sends transactional email via SMTP (net/smtp). Best-effort:
// callers must treat a send failure as non-fatal (a missed notification can
// never fail the triggering request). Disabled (no-op error) when SMTP_HOST
// is unset.
package email

import (
	"fmt"
	"net/smtp"
	"strings"
)

type Sender struct {
	host, port, user, pass, from string
}

func NewSender(host, port, user, pass, from string) *Sender {
	return &Sender{host: host, port: port, user: user, pass: pass, from: from}
}

// Enabled reports whether SMTP is configured.
func (s *Sender) Enabled() bool { return s.host != "" }

// Send delivers a plain-text UTF-8 email. Returns an error on failure; callers
// log it and continue. Uses PLAIN auth when a user is set (STARTTLS via
// net/smtp for 587); no auth otherwise (e.g. a local Mailpit on 1025).
func (s *Sender) Send(to, subject, body string) error {
	if !s.Enabled() {
		return fmt.Errorf("smtp not configured")
	}
	from := s.from
	if from == "" {
		from = s.user
	}
	msg := "From: " + from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n" + body + "\r\n"

	var auth smtp.Auth
	if s.user != "" {
		auth = smtp.PlainAuth("", s.user, s.pass, s.host)
	}
	return smtp.SendMail(s.host+":"+s.port, auth, addrOnly(from), []string{to}, []byte(msg))
}

// addrOnly extracts the bare address from a `Name <addr>` From header.
func addrOnly(from string) string {
	if i := strings.LastIndex(from, "<"); i >= 0 {
		if j := strings.Index(from[i:], ">"); j > 0 {
			return from[i+1 : i+j]
		}
	}
	return from
}

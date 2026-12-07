package mail

import (
	"fmt"
	"log"
	"mime"
	"net/smtp"
	"os"
)

// Send mengirim email teks via SMTP. Tanpa kredensial → tulis ke log (seperti MAIL_MAILER=log).
func Send(to, subject, body string) error {
	host, port, user, pass := os.Getenv("MAIL_HOST"), os.Getenv("MAIL_PORT"), os.Getenv("MAIL_USERNAME"), os.Getenv("MAIL_PASSWORD")
	addr := first(os.Getenv("MAIL_FROM_ADDRESS"), os.Getenv("MAIL_FROM"), "hello@example.com")
	from := addr
	if name := os.ExpandEnv(first(os.Getenv("MAIL_FROM_NAME"), os.Getenv("APP_NAME"))); name != "" { // .env berisi "${APP_NAME}"
		from = mime.QEncoding.Encode("utf-8", name) + " <" + addr + ">"
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s", from, to, mime.QEncoding.Encode("utf-8", subject), body)
	if user == "" || os.Getenv("MAIL_MAILER") == "log" {
		log.Printf("[mail:log]\n%s\n", msg)
		return nil
	}
	return smtp.SendMail(host+":"+port, plainAuth{smtp.PlainAuth("", user, pass, host)}, addr, []string{to}, []byte(msg))
}

// plainAuth: smtp.PlainAuth menolak AUTH tanpa TLS ke host non-localhost; server dev (Mailpit, port 1025) tidak punya TLS.
// shortcut: kredensial terkirim plaintext bila server tidak menawarkan STARTTLS, pakai server ber-TLS di production.
type plainAuth struct{ smtp.Auth }

func (a plainAuth) Start(s *smtp.ServerInfo) (string, []byte, error) {
	cp := *s
	cp.TLS = true
	return a.Auth.Start(&cp)
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

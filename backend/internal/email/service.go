package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"time"

	"github.com/Amonochuka/ganji-backend/internal/auth"
	"github.com/Amonochuka/ganji-backend/internal/config"
	"github.com/Amonochuka/ganji-backend/internal/deals"
)

const sendTimeout = 15 * time.Second

type UserFinder interface {
	FindByID(ctx context.Context, id string) (*auth.User, error)
}

type Service struct {
	cfg   *config.Config
	users UserFinder
	sem   chan struct{}
}

func NewService(cfg *config.Config, users UserFinder) *Service {
	return &Service{cfg: cfg, users: users, sem: make(chan struct{}, 10)}
}

func (s *Service) Enabled() bool {
	return s.cfg.SMTPHost != "" && s.cfg.SMTPPort > 0 && s.cfg.SMTPFrom != "" &&
		((s.cfg.SMTPUser == "") == (s.cfg.SMTPPass == ""))
}

// PaymentLocked, DealDisputed, DealReleased and DealRefunded satisfy
// deals.DealNotifier. They run asynchronously with a bounded lifetime so a
// slow mail server never delays an escrow state transition.
// Both freelancer and client are notified.
func (s *Service) PaymentLocked(_ context.Context, deal *deals.Deal) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendPaymentReceived(ctx, to, name, deal.Title, deal.AmountSats, deal.ID)
	})
}

func (s *Service) DealDisputed(_ context.Context, deal *deals.Deal) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendDealDisputed(ctx, to, name, deal.Title, deal.DisputeReason, deal.ID)
	})
}

func (s *Service) DealReleased(_ context.Context, deal *deals.Deal) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendDealReleased(ctx, to, name, deal.Title, deal.ID)
	})
}

func (s *Service) DealRefunded(_ context.Context, deal *deals.Deal) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendDealRefunded(ctx, to, name, deal.Title, deal.ID)
	})
}

// DealExited is sent when a client exits a deal.
// Both freelancer and client are notified.
func (s *Service) DealExited(_ context.Context, deal *deals.Deal) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendDealExited(ctx, to, name, deal.Title, deal.ID)
	})
}

// MilestoneMoved is sent when a client moves to the next milestone.
// Both freelancer and client are notified.
func (s *Service) MilestoneMoved(_ context.Context, deal *deals.Deal, fromOrder, toOrder int) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendMilestoneMoved(ctx, to, name, deal.Title, deal.ID, fromOrder, toOrder)
	})
}

// AssistRequested notifies both parties when a freelancer asks an operator to review a deal.
func (s *Service) AssistRequested(_ context.Context, deal *deals.Deal, reason string) {
	s.notifyBoth(deal, func(ctx context.Context, to, name string) error {
		return s.SendAssistRequested(ctx, to, name, deal.Title, reason, deal.ID)
	})
}

// notifyBoth sends the notification to both freelancer and client.
func (s *Service) notifyBoth(deal *deals.Deal, send func(context.Context, string, string) error) {
	if !s.Enabled() || s.users == nil {
		return
	}
	select {
	case s.sem <- struct{}{}:
	default:
		log.Printf("email: notification queue full, skipping deal %s", deal.ID)
		return
	}
	go func() {
		defer func() { <-s.sem }()
		ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
		defer cancel()

		// Notify freelancer
		user, err := s.users.FindByID(ctx, deal.FreelancerID)
		if err != nil || user == nil {
			log.Printf("email: look up freelancer for deal %s: %v", deal.ID, err)
		} else if err := send(ctx, user.Email, FirstName(user.DisplayName)); err != nil {
			log.Printf("email: notify freelancer for deal %s: %v", deal.ID, err)
		}

		// Notify client (client_email is the email on the deal)
		if deal.ClientEmail != "" {
			if err := send(ctx, deal.ClientEmail, "Client"); err != nil {
				log.Printf("email: notify client for deal %s: %v", deal.ID, err)
			}
		}
	}()
}

func (s *Service) frontendURL() string {
	if len(s.cfg.FrontendURLs) > 0 {
		return s.cfg.FrontendURLs[0]
	}
	return ""
}

func (s *Service) SendPaymentReceived(ctx context.Context, freelancerEmail, freelancerName, dealTitle string, amountSats int64, dealID string) error {
	if !s.Enabled() {
		return nil // silently skip if not configured
	}

	subject := fmt.Sprintf("💰 Payment Received — \"%s\" Deal Locked", dealTitle)
	htmlBody := paymentReceivedHTML(freelancerName, dealTitle, amountSats, dealID, s.frontendURL())
	textBody := paymentReceivedText(freelancerName, dealTitle, amountSats, dealID, s.frontendURL())

	return s.send(ctx, freelancerEmail, subject, textBody, htmlBody)
}

func (s *Service) SendDealDisputed(ctx context.Context, freelancerEmail, freelancerName, dealTitle, reason string, dealID string) error {
	if !s.Enabled() {
		return nil
	}

	subject := fmt.Sprintf("⚠️ Dispute Raised — \"%s\"", dealTitle)
	htmlBody := dealDisputedHTML(freelancerName, dealTitle, reason, dealID, s.frontendURL())
	textBody := dealDisputedText(freelancerName, dealTitle, reason, dealID, s.frontendURL())

	return s.send(ctx, freelancerEmail, subject, textBody, htmlBody)
}

func (s *Service) SendDealReleased(ctx context.Context, freelancerEmail, freelancerName, dealTitle string, dealID string) error {
	if !s.Enabled() {
		return nil
	}

	subject := fmt.Sprintf("✅ Deal Released — \"%s\"", dealTitle)
	htmlBody := dealReleasedHTML(freelancerName, dealTitle, dealID, s.frontendURL())
	textBody := dealReleasedText(freelancerName, dealTitle, dealID, s.frontendURL())

	return s.send(ctx, freelancerEmail, subject, textBody, htmlBody)
}

func (s *Service) SendDealRefunded(ctx context.Context, freelancerEmail, freelancerName, dealTitle string, dealID string) error {
	if !s.Enabled() {
		return nil
	}

	subject := fmt.Sprintf("❌ Deal Refunded — \"%s\"", dealTitle)
	htmlBody := dealRefundedHTML(freelancerName, dealTitle, dealID, s.frontendURL())
	textBody := dealRefundedText(freelancerName, dealTitle, dealID, s.frontendURL())

	return s.send(ctx, freelancerEmail, subject, textBody, htmlBody)
}

// SendDealExited sends exit notification email to freelancer and client.
func (s *Service) SendDealExited(ctx context.Context, freelancerEmail, freelancerName, dealTitle, dealID string) error {
	if !s.Enabled() {
		return nil
	}

	subject := fmt.Sprintf("🚪 Deal Exited — \"%s\"", dealTitle)
	htmlBody := dealExitedHTML(freelancerName, dealTitle, dealID, s.frontendURL())
	textBody := dealExitedText(freelancerName, dealTitle, dealID, s.frontendURL())

	return s.send(ctx, freelancerEmail, subject, textBody, htmlBody)
}

// SendMilestoneMoved sends milestone move notification email to freelancer and client.
func (s *Service) SendMilestoneMoved(ctx context.Context, freelancerEmail, freelancerName, dealTitle, dealID string, fromOrder, toOrder int) error {
	if !s.Enabled() {
		return nil
	}

	subject := fmt.Sprintf("📈 Milestone Moved — \"%s\" (Milestone %d → %d)", dealTitle, fromOrder, toOrder)
	htmlBody := milestoneMovedHTML(freelancerName, dealTitle, dealID, s.frontendURL(), fromOrder, toOrder)
	textBody := milestoneMovedText(freelancerName, dealTitle, dealID, s.frontendURL(), fromOrder, toOrder)

	return s.send(ctx, freelancerEmail, subject, textBody, htmlBody)
}

// SendAssistRequested notifies a deal participant that operator assistance was requested.
func (s *Service) SendPasswordReset(ctx context.Context, recipientEmail, recipientName, resetToken string) error {
	if !s.Enabled() {
		return nil
	}

	frontendURL := strings.TrimRight(s.frontendURL(), "/")
	resetURL := frontendURL + "/reset-password?token=" + url.QueryEscape(resetToken)
	subject := "Reset your Ganji password"
	htmlBody := passwordResetHTML(recipientName, resetURL)
	textBody := passwordResetText(recipientName, resetURL)
	return s.send(ctx, recipientEmail, subject, textBody, htmlBody)
}

func (s *Service) SendAssistRequested(ctx context.Context, recipientEmail, recipientName, dealTitle, reason, dealID string) error {
	if !s.Enabled() {
		return nil
	}

	subject := fmt.Sprintf("🛟 Operator Assistance Requested — \"%s\"", dealTitle)
	htmlBody := assistRequestedHTML(recipientName, dealTitle, reason, dealID, s.frontendURL())
	textBody := assistRequestedText(recipientName, dealTitle, reason, dealID, s.frontendURL())

	return s.send(ctx, recipientEmail, subject, textBody, htmlBody)
}

func (s *Service) send(ctx context.Context, to, subject, textBody, htmlBody string) error {
	fromAddress, err := parseMailbox(s.cfg.SMTPFrom)
	if err != nil {
		return fmt.Errorf("invalid smtp from address: %w", err)
	}
	toAddress, err := parseMailbox(to)
	if err != nil {
		return fmt.Errorf("invalid recipient address: %w", err)
	}
	if err := safeHeader(subject); err != nil {
		return fmt.Errorf("invalid email subject: %w", err)
	}
	msg, err := buildMessage(s.cfg.SMTPFrom, to, subject, textBody, htmlBody)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("%s:%d", s.cfg.SMTPHost, s.cfg.SMTPPort)
	tlsConfig := &tls.Config{
		ServerName: s.cfg.SMTPHost,
		MinVersion: tls.VersionTLS12,
	}
	dialer := &net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	if s.cfg.SMTPEncryption == "implicit_tls" {
		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("smtp tls handshake: %w", err)
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, s.cfg.SMTPHost)
	if err != nil {
		return fmt.Errorf("new smtp client: %w", err)
	}
	defer client.Quit()

	if s.cfg.SMTPEncryption == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("smtp server does not advertise STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	} else if s.cfg.SMTPEncryption != "none" && s.cfg.SMTPEncryption != "implicit_tls" {
		return fmt.Errorf("unsupported SMTP_ENCRYPTION %q", s.cfg.SMTPEncryption)
	}

	if s.cfg.SMTPUser != "" {
		auth := smtp.PlainAuth("", s.cfg.SMTPUser, s.cfg.SMTPPass, s.cfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(fromAddress); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := client.Rcpt(toAddress); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	_, err = w.Write(msg)
	if err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	err = w.Close()
	if err != nil {
		return fmt.Errorf("smtp close: %w", err)
	}

	return nil
}

func buildMessage(from, to, subject, textBody, htmlBody string) ([]byte, error) {
	boundary, err := mimeBoundary()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(fmt.Sprintf("From: %s\r\n", from))
	buf.WriteString(fmt.Sprintf("To: %s\r\n", to))
	buf.WriteString(fmt.Sprintf("Subject: %s\r\n", mime.QEncoding.Encode("UTF-8", subject)))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n", boundary))
	buf.WriteString("\r\n")
	buf.WriteString("--" + boundary + "\r\n")
	buf.WriteString("Content-Type: text/plain; charset=UTF-8\r\n\r\n")
	buf.WriteString(textBody)
	buf.WriteString("\r\n\r\n")
	buf.WriteString("--" + boundary + "\r\n")
	buf.WriteString("Content-Type: text/html; charset=UTF-8\r\n\r\n")
	buf.WriteString(htmlBody)
	buf.WriteString("\r\n\r\n")
	buf.WriteString("--" + boundary + "--\r\n")
	return buf.Bytes(), nil
}

func parseMailbox(value string) (string, error) {
	if err := safeHeader(value); err != nil {
		return "", err
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address == "" {
		return "", errors.New("not an email address")
	}
	return address.Address, nil
}

func safeHeader(value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return errors.New("header contains a newline")
	}
	return nil
}

func mimeBoundary() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate MIME boundary: %w", err)
	}
	return "ganji-" + hex.EncodeToString(b), nil
}

package email

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"
)

func formatSats(sats int64) string {
	return fmt.Sprintf("%.8f", float64(sats)/1e8)
}

func renderTemplate(tmpl string, data map[string]string) string {
	t, err := template.New("email").Parse(tmpl)
	if err != nil {
		return fmt.Sprintf("Template error: %v", err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return fmt.Sprintf("Template execution error: %v", err)
	}
	return buf.String()
}

// FirstName extracts the first name used in email greetings.
func FirstName(displayName string) string {
	parts := strings.Fields(displayName)
	if len(parts) > 0 {
		return parts[0]
	}
	return displayName
}

func paymentReceivedHTML(name, title string, amountSats int64, dealID, frontendURL string) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;">
  <div style="background: linear-gradient(135deg, #10b981 0%, #059669 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;">
    <h1 style="color: white; margin: 0; font-size: 24px;">💰 Payment Received</h1>
  </div>
  <div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;">
    <p>Hi {{.Name}},</p>
    <p>Your client has paid the hold invoice for deal <strong>{{.Title}}</strong>.</p>
    <div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #10b981; margin: 20px 0;">
      <p style="margin: 0 0 10px;"><strong>Amount:</strong> {{.Amount}} BTC ({{.Sats}} sats)</p>
      <p style="margin: 0;"><strong>Status:</strong> <span style="color: #10b981; font-weight: 600;">LOCKED</span> — funds are now held in escrow</p>
    </div>
    <p>Next step: Submit your work via the dashboard.</p>
    <p style="text-align: center; margin: 30px 0;">
      <a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #10b981; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a>
    </p>
    <hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;">
    <p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p>
  </div>
</body>
</html>
`
	data := map[string]string{
		"Name": name, "Title": title, "Amount": formatSats(amountSats),
		"Sats": fmt.Sprintf("%d", amountSats), "DealID": dealID,
		"FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST"),
	}
	return renderTemplate(tmpl, data)
}

func paymentReceivedText(name, title string, amountSats int64, dealID, frontendURL string) string {
	return fmt.Sprintf(`Hi %s,

Your client has paid the hold invoice for deal "%s".

Amount: %s BTC (%d sats)
Status: LOCKED — funds are now held in escrow

Next step: Submit your work via the dashboard.

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, formatSats(amountSats), amountSats, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func dealDisputedHTML(name, title, reason, dealID, frontendURL string) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;">
  <div style="background: linear-gradient(135deg, #f59e0b 0%, #d97706 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;"><h1 style="color: white; margin: 0; font-size: 24px;">⚠️ Dispute Raised</h1></div>
  <div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;">
    <p>Hi {{.Name}},</p><p>The client has raised a dispute on deal <strong>{{.Title}}</strong>.</p>
    <div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #f59e0b; margin: 20px 0;"><p style="margin: 0 0 10px;"><strong>Client's Reason:</strong></p><p style="margin: 0; font-style: italic; color: #6b7280;">{{.Reason}}</p></div>
    <p>The deal is now frozen in the <strong>DISPUTED</strong> state. An operator will review and decide to either release the funds to you or refund the client.</p>
    <p style="text-align: center; margin: 30px 0;"><a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #f59e0b; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a></p>
    <hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;"><p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p>
  </div>
</body>
</html>
`
	data := map[string]string{"Name": name, "Title": title, "Reason": reason, "DealID": dealID, "FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST")}
	return renderTemplate(tmpl, data)
}

func dealDisputedText(name, title, reason, dealID, frontendURL string) string {
	return fmt.Sprintf(`Hi %s,

The client has raised a dispute on deal "%s".

Client's Reason: %s

The deal is now frozen in the DISPUTED state. An operator will review and decide to either release the funds to you or refund the client.

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, reason, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func dealReleasedHTML(name, title, dealID, frontendURL string) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;">
  <div style="background: linear-gradient(135deg, #10b981 0%, #059669 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;"><h1 style="color: white; margin: 0; font-size: 24px;">✅ Deal Released</h1></div>
  <div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;"><p>Hi {{.Name}},</p><p>Deal <strong>{{.Title}}</strong> has been released. The escrow has been settled and funds have been forwarded to your Lightning invoice.</p><div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #10b981; margin: 20px 0;"><p style="margin: 0;"><strong>Status:</strong> <span style="color: #10b981; font-weight: 600;">RELEASED</span></p></div><p>This work has been anchored to your Live CV as a verified entry.</p><p style="text-align: center; margin: 30px 0;"><a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #10b981; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a></p><hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;"><p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p></div>
</body>
</html>
`
	data := map[string]string{"Name": name, "Title": title, "DealID": dealID, "FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST")}
	return renderTemplate(tmpl, data)
}

func dealReleasedText(name, title, dealID, frontendURL string) string {
	return fmt.Sprintf(`Hi %s,

Deal "%s" has been released. The escrow has been settled and funds have been forwarded to your Lightning invoice.

Status: RELEASED

This work has been anchored to your Live CV as a verified entry.

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func dealRefundedHTML(name, title, dealID, frontendURL string) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;"><div style="background: linear-gradient(135deg, #ef4444 0%, #dc2626 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;"><h1 style="color: white; margin: 0; font-size: 24px;">❌ Deal Refunded</h1></div><div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;"><p>Hi {{.Name}},</p><p>Deal <strong>{{.Title}}</strong> has been refunded. The hold invoice was cancelled and funds have been returned to the client.</p><div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #ef4444; margin: 20px 0;"><p style="margin: 0;"><strong>Status:</strong> <span style="color: #ef4444; font-weight: 600;">REFUNDED</span></p></div><p style="text-align: center; margin: 30px 0;"><a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #ef4444; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a></p><hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;"><p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p></div>
</body>
</html>
`
	data := map[string]string{"Name": name, "Title": title, "DealID": dealID, "FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST")}
	return renderTemplate(tmpl, data)
}

func dealRefundedText(name, title, dealID, frontendURL string) string {
	return fmt.Sprintf(`Hi %s,

Deal "%s" has been refunded. The hold invoice was cancelled and funds have been returned to the client.

Status: REFUNDED

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func dealExitedHTML(name, title, dealID, frontendURL string) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;"><div style="background: linear-gradient(135deg, #f59e0b 0%, #d97706 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;"><h1 style="color: white; margin: 0; font-size: 24px;">🚪 Deal Exited</h1></div><div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;"><p>Hi {{.Name}},</p><p>Your client has exited the deal <strong>{{.Title}}</strong>.</p><div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #f59e0b; margin: 20px 0;"><p style="margin: 0;"><strong>Status:</strong> <span style="color: #f59e0b; font-weight: 600;">EXITED</span></p></div><p>The deal has been closed at the client's request. Any work completed will be kept.</p><p style="text-align: center; margin: 30px 0;"><a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #f59e0b; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a></p><hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;"><p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p></div>
</body>
</html>
`
	data := map[string]string{"Name": name, "Title": title, "DealID": dealID, "FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST")}
	return renderTemplate(tmpl, data)
}

func dealExitedText(name, title, dealID, frontendURL string) string {
	return fmt.Sprintf(`Hi %s,

Your client has exited the deal "%s".

Status: EXITED

The deal has been closed at the client's request. Any work completed will be kept.

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func milestoneMovedHTML(name, title, dealID, frontendURL string, fromOrder, toOrder int) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;"><div style="background: linear-gradient(135deg, #8b5cf6 0%, #7c3aed 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;"><h1 style="color: white; margin: 0; font-size: 24px;">📈 Milestone Moved</h1></div><div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;"><p>Hi {{.Name}},</p><p>The deal <strong>{{.Title}}</strong> moved from milestone #{{.FromOrder}} to #{{.ToOrder}}.</p><div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #8b5cf6; margin: 20px 0;"><p style="margin: 0;"><strong>Status:</strong> <span style="color: #8b5cf6; font-weight: 600;">IN PROGRESS</span></p></div><p>Please continue with the next milestone's work.</p><p style="text-align: center; margin: 30px 0;"><a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #8b5cf6; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a></p><hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;"><p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p></div>
</body>
</html>
`
	data := map[string]string{"Name": name, "Title": title, "DealID": dealID, "FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST"), "FromOrder": fmt.Sprintf("%d", fromOrder), "ToOrder": fmt.Sprintf("%d", toOrder)}
	return renderTemplate(tmpl, data)
}

func milestoneMovedText(name, title, dealID, frontendURL string, fromOrder, toOrder int) string {
	return fmt.Sprintf(`Hi %s,

The deal "%s" moved from milestone #%d to #%d.

Status: IN PROGRESS

Please continue with the next milestone's work.

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, fromOrder, toOrder, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func assistRequestedHTML(name, title, reason, dealID, frontendURL string) string {
	tmpl := `
<!DOCTYPE html>
<html>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px;"><div style="background: linear-gradient(135deg, #f59e0b 0%, #d97706 100%); padding: 30px; border-radius: 12px 12px 0 0; text-align: center;"><h1 style="color: white; margin: 0; font-size: 24px;">🛟 Assistance Requested</h1></div><div style="background: #f9fafb; padding: 30px; border-radius: 0 0 12px 12px; border: 1px solid #e5e7eb; border-top: none;"><p>Hi {{.Name}},</p><p>Operator assistance has been requested on the deal <strong>{{.Title}}</strong>.</p><div style="background: white; padding: 20px; border-radius: 8px; border-left: 4px solid #f59e0b; margin: 20px 0;"><p style="margin: 0;"><strong>Reason:</strong> {{.Reason}}</p></div><p>Please review the deal status and respond before an operator resolves the request.</p><p style="text-align: center; margin: 30px 0;"><a href="{{.FrontendURL}}/deals/{{.DealID}}" style="background: #f59e0b; color: white; padding: 12px 24px; border-radius: 6px; text-decoration: none; font-weight: 600;">View Deal</a></p><hr style="border: none; border-top: 1px solid #e5e7eb; margin: 20px 0;"><p style="font-size: 12px; color: #9ca3af;">Deal ID: {{.DealID}} • {{.Time}}</p></div>
</body>
</html>
`
	data := map[string]string{"Name": name, "Title": title, "Reason": reason, "DealID": dealID, "FrontendURL": frontendURL, "Time": time.Now().Format("Jan 2, 2006 15:04 MST")}
	return renderTemplate(tmpl, data)
}

func assistRequestedText(name, title, reason, dealID, frontendURL string) string {
	return fmt.Sprintf(`Hi %s,

Operator assistance has been requested on the deal "%s".

Reason: %s

Please review the deal status and respond before an operator resolves the request.

View deal: %s/deals/%s

Deal ID: %s
Time: %s
`, name, title, reason, frontendURL, dealID, dealID, time.Now().Format("Jan 2, 2006 15:04 MST"))
}

func passwordResetHTML(name, resetURL string) string {
	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background:#0a0c0e;color:#faf9f6;font-family:Arial,sans-serif;"><div style="max-width:560px;margin:0 auto;border:1px solid #22262b;border-radius:8px;overflow:hidden;background:#111316;"><div style="background:#d4a843;padding:24px;text-align:center;color:#0a0c0e;font-size:20px;font-weight:700;">Ganji password reset</div><div style="padding:24px;"><p>Hi %s,</p><p>We received a request to reset your Ganji password.</p><p style="text-align:center;margin:28px 0;"><a href="%s" style="background:#d4a843;color:#0a0c0e;padding:12px 20px;border-radius:6px;text-decoration:none;font-weight:700;">Reset password</a></p><p>This link expires in 30 minutes and can only be used once.</p><p>If you did not request this, you can ignore this email. Your password has not changed.</p></div></div>
</body>
</html>`, template.HTMLEscapeString(name), template.HTMLEscapeString(resetURL))
}

func passwordResetText(name, resetURL string) string {
	return fmt.Sprintf(`Hi %s,

We received a request to reset your Ganji password.

Reset your password: %s

This link expires in 30 minutes and can only be used once.

If you did not request this, you can ignore this email. Your password has not changed.
`, name, resetURL)
}

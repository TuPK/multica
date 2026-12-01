package mailer

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"
)

const (
	signupApprovedSubjectVI = "[Delegora] Your account has been activated / Tài khoản Delegora đã được kích hoạt"
	signupApprovedSubjectEN = "Your Delegora account has been activated"
)

var vietnamTime = time.FixedZone("ICT", 7*60*60)

// SignupApprovedEmail carries the details shown in the signup approval notice.
type SignupApprovedEmail struct {
	PlanKey     string
	PlanName    string
	AccountKind string
	Language    string
	AppURL      string
	TrialEndsAt *time.Time
}

// SendSignupApproved sends one activation email after an operator approves a
// pending signup account. The address must be a plain email address, and when
// msg.AppURL is set it must be an http or https URL without query parameters.
func (m *Mailer) SendSignupApproved(ctx context.Context, to string, msg SignupApprovedEmail) error {
	appURL := strings.TrimSpace(msg.AppURL)
	if appURL != "" {
		u, err := url.Parse(appURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.User != nil {
			return errors.New("mailer: the web app address is not an http or https URL")
		}
	}

	plan := html.EscapeString(resolvePlanLabel(msg.PlanKey, msg.PlanName))
	lang := normalizeLang(msg.Language)
	kind := html.EscapeString(accountKindLabel(msg.AccountKind, lang))

	var trialHTML, signInHTML, subj, body string
	if msg.TrialEndsAt != nil && !msg.TrialEndsAt.IsZero() {
		dateStr := msg.TrialEndsAt.In(vietnamTime).Format("02/01/2006")
		if lang == "en" {
			trialHTML = fmt.Sprintf(`<li>Trial ends: <strong>%s</strong></li>`, html.EscapeString(dateStr))
		} else {
			trialHTML = fmt.Sprintf(`<li>Thời gian dùng thử đến hết ngày: <strong>%s</strong></li>`, html.EscapeString(dateStr))
		}
	}
	if appURL != "" {
		link := html.EscapeString(appURL)
		if lang == "en" {
			signInHTML = fmt.Sprintf(`<p>To sign in, open <a href="%s">%s</a>, enter this email address, and request a sign-in code.</p>`, link, link)
		} else {
			signInHTML = fmt.Sprintf(`<p>Để đăng nhập, hãy mở <a href="%s">%s</a>, nhập địa chỉ email này và nhận mã đăng nhập.</p>`, link, link)
		}
	}

	if lang == "en" {
		subj = signupApprovedSubjectEN
		body = fmt.Sprintf(`<div style="font-family: sans-serif; max-width: 480px; margin: 0 auto;">
<h2>Your Delegora account has been activated</h2>
<p>Hello, your registration request for Delegora has been approved and your account is now active.</p>
<ul>
<li>Plan: <strong>%s</strong></li>
<li>Account type: <strong>%s</strong></li>
%s
</ul>
%s
<p style="color: #666; font-size: 14px;">If you did not request this account, you can ignore this email.</p>
</div>`, plan, kind, trialHTML, signInHTML)
	} else {
		subj = signupApprovedSubjectVI
		body = fmt.Sprintf(`<div style="font-family: sans-serif; max-width: 480px; margin: 0 auto;">
<h2>Tài khoản Delegora của bạn đã được kích hoạt</h2>
<p>Xin chào, yêu cầu đăng ký tài khoản Delegora của bạn đã được phê duyệt và kích hoạt.</p>
<ul>
<li>Gói sử dụng: <strong>%s</strong></li>
<li>Loại tài khoản: <strong>%s</strong></li>
%s
</ul>
%s
<p style="color: #666; font-size: 14px;">Nếu bạn không thực hiện yêu cầu này, có thể bỏ qua email này.</p>
</div>`, plan, kind, trialHTML, signInHTML)
	}

	return m.deliver(ctx, to, subj, body, "signup approval notice")
}

func normalizeLang(lang string) string {
	trimmed := strings.ToLower(strings.TrimSpace(lang))
	if trimmed == "en" || strings.HasPrefix(trimmed, "en-") || strings.HasPrefix(trimmed, "en_") {
		return "en"
	}
	return "vi"
}

func resolvePlanLabel(planKey, planName string) string {
	if name := strings.TrimSpace(planName); name != "" {
		return name
	}
	key := strings.TrimSpace(planKey)
	if key == "" {
		return "Free"
	}
	parts := strings.FieldsFunc(key, func(r rune) bool {
		return r == '_' || r == '-' || r == ' '
	})
	if len(parts) == 0 {
		return "Free"
	}
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
	}
	return strings.Join(parts, " ")
}

func accountKindLabel(kind, lang string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "business":
		if lang == "en" {
			return "Business"
		}
		return "Doanh nghiệp"
	default:
		if lang == "en" {
			return "Individual"
		}
		return "Cá nhân"
	}
}

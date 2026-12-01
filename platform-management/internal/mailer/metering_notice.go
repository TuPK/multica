package mailer

import (
	"context"
	"fmt"
	"html"
	"time"
)

// SendMeteringNotice tells one owner or admin of a workspace the day from which
// usage is charged. The notice gives the date only: no price, rate or margin.
// The address must be a plain address.
func (m *Mailer) SendMeteringNotice(ctx context.Context, to string, meteredFrom time.Time) error {
	day := html.EscapeString(meteredFrom.UTC().Format("January 2, 2006"))
	subject := "Usage charges start on " + day
	body := fmt.Sprintf(`<div style="font-family: sans-serif; max-width: 480px; margin: 0 auto;">
<h2>Usage charges start on %s</h2>
<p>From <strong>%s</strong> (UTC), the tasks run by the agents in your workspace are charged as usage.</p>
<p style="color: #666; font-size: 14px;">If you have questions, contact your platform administrator.</p>
</div>`, day, day)
	return m.deliver(ctx, to, subject, body, "metering notice")
}

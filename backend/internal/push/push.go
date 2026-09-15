// Package push sends Web Push notifications to browsers that asked for them.
//
// Reminders are the one part of the tracker that reaches a person when the
// app is closed, which is the whole point of a reminder. Web Push is the way
// a website does that without an app store: the browser holds a subscription,
// we sign a message with our VAPID key, the browser's push service delivers
// it, and the service worker draws the notification.
package push

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// Subscription is what the browser handed us: where to send and the keys to
// encrypt with.
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// ErrGone means the browser has dropped the subscription; the row should go.
var ErrGone = errors.New("push: subscription gone")

// Sender signs and sends. Nil-safe: a Sender built without keys is disabled
// and every Send says so rather than failing later.
type Sender struct {
	public  string
	private string
	subject string
}

// NewSenderFromEnv reads VAPID_PUBLIC_KEY, VAPID_PRIVATE_KEY and
// VAPID_SUBJECT. Missing keys disable push; nothing else breaks.
func NewSenderFromEnv() *Sender {
	s := &Sender{
		public:  strings.TrimSpace(os.Getenv("VAPID_PUBLIC_KEY")),
		private: strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY")),
		subject: strings.TrimSpace(os.Getenv("VAPID_SUBJECT")),
	}
	if s.subject == "" {
		s.subject = "mailto:admin@localhost"
	}
	return s
}

func (s *Sender) Enabled() bool {
	return s != nil && s.public != "" && s.private != ""
}

// PublicKey is what the browser needs to subscribe.
func (s *Sender) PublicKey() string {
	if s == nil {
		return ""
	}
	return s.public
}

// Send delivers one payload to one subscription.
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte) error {
	if !s.Enabled() {
		return errors.New("push: not configured")
	}

	resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, &webpush.Options{
		Subscriber:      s.subject,
		VAPIDPublicKey:  s.public,
		VAPIDPrivateKey: s.private,
		TTL:             int((2 * time.Hour).Seconds()),
		Urgency:         webpush.UrgencyNormal,
	})
	if err != nil {
		return fmt.Errorf("push: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode >= 400:
		return fmt.Errorf("push: status %d", resp.StatusCode)
	}
	return nil
}

// GenerateKeys makes a fresh VAPID pair, for cmd/vapid.
func GenerateKeys() (private, public string, err error) {
	return webpush.GenerateVAPIDKeys()
}

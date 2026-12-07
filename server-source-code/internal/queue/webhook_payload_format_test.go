package queue

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestResolveWebhookFormat(t *testing.T) {
	const (
		discordURL = "https://discord.com/api/webhooks/123/tok"
		slackURL   = "https://hooks.slack.com/services/T/B/X"
		customURL  = "https://relay.example.com/notify/patchmon"
	)
	cases := []struct {
		name, configured, url, want string
	}{
		{"empty auto-detects discord", "", discordURL, webhookFormatDiscord},
		{"auto auto-detects slack", "auto", slackURL, webhookFormatSlackCompatible},
		{"auto on custom URL is generic", "auto", customURL, webhookFormatGeneric},
		{"forced discord on custom URL", "discord", customURL, webhookFormatDiscord},
		{"forced discord is case-insensitive", " Discord ", customURL, webhookFormatDiscord},
		{"forced slack_compatible on custom URL", "slack_compatible", customURL, webhookFormatSlackCompatible},
		{"slack alias", "slack", customURL, webhookFormatSlackCompatible},
		{"forced generic overrides discord host", "generic", discordURL, webhookFormatGeneric},
		{"unknown value falls back to auto", "teams", discordURL, webhookFormatDiscord},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveWebhookFormat(tc.configured, tc.url); got != tc.want {
				t.Errorf("resolveWebhookFormat(%q, %q) = %q, want %q", tc.configured, tc.url, got, tc.want)
			}
		})
	}
}

// captureFormatted posts through post to a stub receiver on a custom path with
// the given payload_format and returns the decoded body the receiver saw.
func captureFormatted(t *testing.T, format string, post func(t *testing.T, cfg string)) map[string]interface{} {
	t.Helper()

	prev := outboundClient
	outboundClient = func(d time.Duration) *http.Client { return &http.Client{Timeout: d} }
	t.Cleanup(func() { outboundClient = prev })

	ch := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		ch <- b
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg, err := json.Marshal(map[string]string{
		"url":            srv.URL + "/relay/patchmon",
		"payload_format": format,
	})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	post(t, string(cfg))

	var body []byte
	select {
	case body = <-ch:
	default:
		t.Fatal("receiver was never called")
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("unmarshal captured body %q: %v", string(body), err)
	}
	return decoded
}

func TestForcedDiscordFormatOnCustomURL(t *testing.T) {
	got := captureFormatted(t, "discord", func(t *testing.T, cfg string) {
		t.Helper()
		h := &NotificationDeliverHandler{}
		if err := h.sendWebhook(context.Background(), cfg, testPayload()); err != nil {
			t.Fatalf("sendWebhook: %v", err)
		}
	})
	embeds, ok := got["embeds"].([]interface{})
	if !ok || len(embeds) != 1 {
		t.Fatalf("custom URL with payload_format=discord did not get a Discord embed; got %v", got)
	}
	if _, ok := got["event_type"]; ok {
		t.Errorf("Discord body should not carry the generic event_type key; got %v", got)
	}
}

func TestForcedDiscordFormatScheduledReportOnCustomURL(t *testing.T) {
	got := captureFormatted(t, "discord", func(t *testing.T, cfg string) {
		t.Helper()
		if err := sendScheduledWebhook(context.Background(), cfg, reportSubject, reportHTML, reportCSV); err != nil {
			t.Fatalf("sendScheduledWebhook: %v", err)
		}
	})
	if _, ok := got["embeds"].([]interface{}); !ok {
		t.Fatalf("custom URL with payload_format=discord did not get a Discord report embed; got %v", got)
	}
}

func TestForcedSlackFormatOnCustomURL(t *testing.T) {
	got := captureFormatted(t, "slack_compatible", func(t *testing.T, cfg string) {
		t.Helper()
		h := &NotificationDeliverHandler{}
		if err := h.sendWebhook(context.Background(), cfg, testPayload()); err != nil {
			t.Fatalf("sendWebhook: %v", err)
		}
	})
	if got["icon_emoji"] != ":bell:" || len(got) != 3 {
		t.Fatalf("custom URL with payload_format=slack_compatible did not get the Slack body; got %v", got)
	}
}

func TestAutoFormatOnCustomURLStaysGeneric(t *testing.T) {
	got := captureFormatted(t, "auto", func(t *testing.T, cfg string) {
		t.Helper()
		h := &NotificationDeliverHandler{}
		if err := h.sendWebhook(context.Background(), cfg, testPayload()); err != nil {
			t.Fatalf("sendWebhook: %v", err)
		}
	})
	if _, ok := got["event_type"]; !ok {
		t.Fatalf("auto format on a custom URL should keep the generic body; got %v", got)
	}
}

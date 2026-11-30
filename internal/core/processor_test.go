package core

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeAudit struct {
	status, detail string
	calls          int
}

func (f *fakeAudit) WriteAuditLog(_ context.Context, _ Event, _ *Rule, status, detail string) (int, error) {
	f.status, f.detail = status, detail
	f.calls++
	return 1, nil
}

type fakeRecipients struct {
	members []Recipient
	err     error
}

func (f fakeRecipients) LoadGroupMembers(context.Context, string) ([]Recipient, error) {
	return f.members, f.err
}

type fakeNotifier struct {
	channel string
	err     error
	called  int
}

func (f *fakeNotifier) Channel() string { return f.channel }
func (f *fakeNotifier) Notify(context.Context, []Recipient, string) error {
	f.called++
	return f.err
}

type staticRules struct{ rules []Rule }

func (s staticRules) LoadRules(context.Context) ([]Rule, error) { return s.rules, nil }

func run(t *testing.T, channels []string, notifiers []*fakeNotifier, rec fakeRecipients) *fakeAudit {
	t.Helper()
	engine := NewRuleEngine(staticRules{rules: []Rule{{ID: 1, Source: "MANUAL", Keyword: "K", TargetGroup: "G", Channels: channels}}})
	if err := engine.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	notif := map[string]Notifier{}
	for _, n := range notifiers {
		notif[n.channel] = n
	}
	audit := &fakeAudit{}
	p := &Processor{Rules: engine, Audit: audit, Recipients: rec, Notifiers: notif, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	p.process(context.Background(), Event{Source: "MANUAL", Keyword: "K", Text: "x", ReceivedAt: time.Now()})
	return audit
}

var oneMember = fakeRecipients{members: []Recipient{{Email: "a@example.org"}}}

func TestDispatch_AllChannelsOKIsDispatchedWithoutDetail(t *testing.T) {
	a := run(t, []string{"email", "sms"}, []*fakeNotifier{{channel: "email"}, {channel: "sms"}}, oneMember)
	if a.status != StatusDispatched || a.detail != "" {
		t.Fatalf("status=%q detail=%q", a.status, a.detail)
	}
}

func TestDispatch_OneChannelFailsOtherWorks_DispatchedWithDetail(t *testing.T) {
	mail := &fakeNotifier{channel: "email", err: errors.New("tls: bad certificate")}
	sms := &fakeNotifier{channel: "sms"}
	a := run(t, []string{"email", "sms"}, []*fakeNotifier{mail, sms}, oneMember)
	if a.status != StatusDispatched || !strings.Contains(a.detail, "email: tls: bad certificate") {
		t.Fatalf("partial failure must stay DISPATCHED but be reported: status=%q detail=%q", a.status, a.detail)
	}
	if sms.called != 1 {
		t.Fatal("a failing channel must not block the other channels")
	}
}

func TestDispatch_EveryChannelFailsIsError(t *testing.T) {
	a := run(t, []string{"email"}, []*fakeNotifier{{channel: "email", err: errors.New("connection refused")}}, oneMember)
	if a.status != StatusError || !strings.Contains(a.detail, "connection refused") {
		t.Fatalf("status=%q detail=%q — the event log must not say 'dispatched' when nothing was delivered", a.status, a.detail)
	}
}

func TestDispatch_UnknownChannelCountsAsFailure(t *testing.T) {
	a := run(t, []string{"teams"}, nil, oneMember)
	if a.status != StatusError || !strings.Contains(a.detail, "teams: Kanal nicht eingerichtet") {
		t.Fatalf("status=%q detail=%q", a.status, a.detail)
	}
	b := run(t, []string{"teams", "email"}, []*fakeNotifier{{channel: "email"}}, oneMember)
	if b.status != StatusDispatched || !strings.Contains(b.detail, "teams") {
		t.Fatalf("one missing channel of two: status=%q detail=%q", b.status, b.detail)
	}
}

func TestDispatch_GroupWithoutMembersIsErrorAndNobodyIsCalled(t *testing.T) {
	mail := &fakeNotifier{channel: "email"}
	a := run(t, []string{"email"}, []*fakeNotifier{mail}, fakeRecipients{})
	if a.status != StatusError || !strings.Contains(a.detail, "keine aktiven Mitglieder") {
		t.Fatalf("status=%q detail=%q", a.status, a.detail)
	}
	if mail.called != 0 {
		t.Fatal("no notification may be attempted for an empty group")
	}
}

func TestDispatch_RecipientLoadFailureIsError(t *testing.T) {
	a := run(t, []string{"email"}, []*fakeNotifier{{channel: "email"}}, fakeRecipients{err: errors.New("db down")})
	if a.status != StatusError || !strings.Contains(a.detail, "konnten nicht geladen werden") {
		t.Fatalf("status=%q detail=%q", a.status, a.detail)
	}
}

func TestFailText_Shortens(t *testing.T) {
	got := failText("email", strings.Repeat("x", 500))
	if len(got) > 215 || !strings.HasPrefix(got, "email: ") {
		t.Fatalf("len=%d", len(got))
	}
}

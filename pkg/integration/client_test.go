package integration_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/integration/integrationtest"
)

// newClient sets an installation up on the fake, and answers its client.
func newClient(
	t *testing.T,
	fake *integrationtest.Server,
	scopes []string,
	opts ...integration.Option,
) (*integration.Client, integrationtest.Installation) {
	t.Helper()
	in := fake.AddInstallation("Bot", scopes, nil)
	opts = append([]integration.Option{integration.WithHTTPClient(fake.Client()), integration.WithLogger(quiet)},
		opts...)
	return integration.NewClient(exchange(t, fake, in.ID), opts...), in
}

func TestClientTokens(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, in := newClient(t, fake, []string{"chats:read"})

	// Concurrent calls share one token.
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := c.Me(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := fake.TokenRequests(); n != 1 {
		t.Fatalf("%d token requests, want 1", n)
	}

	// A token refused (401) is renewed, and the call made again.
	fake.ExpireTokens()
	me, err := c.Me(t.Context())
	if err != nil || me.UserID != in.BotID || me.Name != "Bot" || me.Kind != "bot" {
		t.Fatalf("Me answered %+v, %v", me, err)
	}
	if n := fake.TokenRequests(); n != 2 {
		t.Fatalf("%d token requests, want 2", n)
	}

	// Removed or rotated: invalid_client.
	fake.RotateSecret(in.ID, "https://bot.example.com/setup")
	if _, err = c.Me(t.Context()); !errors.Is(err, integration.ErrInvalidClient) {
		t.Fatalf("Me answered %v, want ErrInvalidClient", err)
	}
}

func TestClientErrors(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, _ := newClient(t, fake, []string{"tasks:read"})
	task := fake.AddTask(integrationtest.NewID(), "Write the SDK")

	got, err := c.GetTask(t.Context(), task["project"].(string), task["id"].(string))
	if err != nil || got.Name != "Write the SDK" {
		t.Fatalf("GetTask answered %+v, %v", got, err)
	}
	if _, err = c.GetTask(t.Context(), integrationtest.NewID(), integrationtest.NewID()); !errors.Is(
		err, integration.ErrNotFound) {
		t.Fatalf("GetTask answered %v, want ErrNotFound", err)
	}

	// A scope missing.
	_, err = c.CommentTask(t.Context(), task["project"].(string), task["id"].(string), "", "hi")
	apiErr, ok := errors.AsType[*integration.APIError](err)
	if !ok || !errors.Is(err, integration.ErrScope) || apiErr.MissingScope() != integration.TasksWrite {
		t.Fatalf("CommentTask answered %v, want IntegrationScope tasks:write", err)
	}

	// Past the rate limit.
	fake.RateLimit(1)
	_, err = c.Me(t.Context())
	apiErr, ok = errors.AsType[*integration.APIError](err)
	if !ok || !errors.Is(err, integration.ErrRateLimited) || apiErr.RetryAfter != time.Second {
		t.Fatalf("Me answered %v, want RateLimit after 1 s", err)
	}

	// Integrations off.
	fake.SetOff(true)
	if _, err = c.Me(t.Context()); !errors.Is(err, integration.ErrUnavailable) {
		t.Fatalf("Me answered %v, want ErrUnavailable", err)
	}
	fake.ExpireTokens()
	if _, err = c.Me(t.Context()); !errors.Is(err, integration.ErrUnavailable) {
		t.Fatalf("a token while off answered %v, want ErrUnavailable", err)
	}
}

func TestClientRateLimitRetries(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, in := newClient(t, fake, []string{"chats:read"}, integration.WithRateLimitRetries(1, 0))
	fake.RateLimit(1)
	start := time.Now()
	me, err := c.Me(t.Context())
	if err != nil || me.UserID != in.BotID {
		t.Fatalf("Me answered %+v, %v", me, err)
	}
	if time.Since(start) < time.Second {
		t.Fatal("the Retry-After was not waited for")
	}
}

func TestClientMembers(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, in := newClient(t, fake, []string{"chats:read"})
	alice := fake.AddMember("Alice", "Martin")

	people, err := c.ListMembers(t.Context(), integration.MembersQuery{Kind: "person", Limit: 10})
	if err != nil || len(people) != 1 || people[0].Name != "Alice Martin" {
		t.Fatalf("ListMembers answered %+v, %v", people, err)
	}
	both, err := c.GetMembers(t.Context(), alice, in.BotID)
	if err != nil || len(both) != 2 {
		t.Fatalf("GetMembers answered %+v, %v", both, err)
	}
	if err = c.Do(t.Context(), "GET", "https://elsewhere.example.com/x", nil, nil); err == nil {
		t.Fatal("Do called another host")
	}
}

func TestClientMemberLocale(t *testing.T) {
	fake := integrationtest.NewServer()
	defer fake.Close()
	c, in := newClient(t, fake, []string{"chats:read"})
	alice := fake.AddMember("Alice", "Martin")

	check := func(user, locale, zone string, profile *string) {
		t.Helper()
		one, err := c.GetMember(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		batch, err := c.GetMembers(t.Context(), user)
		if err != nil || len(batch) != 1 {
			t.Fatalf("GetMembers answered %+v, %v", batch, err)
		}
		for _, m := range []integration.Member{*one, batch[0]} {
			if m.EffectiveLocale != locale || m.EffectiveTimeZone != zone {
				t.Errorf("the member is %q, %q; want %q, %q", m.EffectiveLocale, m.EffectiveTimeZone, locale, zone)
			}
			if (m.TimeZone == nil) != (profile == nil) || profile != nil && *m.TimeZone != *profile {
				t.Errorf("the profile's time zone is %v", m.TimeZone)
			}
		}
	}
	check(alice, "en_US", "UTC", nil)
	check(in.BotID, "en_US", "UTC", nil)

	fake.SetMemberLocale(alice, "fr_FR")
	fake.SetMemberTimeZone(alice, "Europe/Paris")
	check(alice, "fr_FR", "Europe/Paris", new("Europe/Paris"))

	// As an older server.
	fake.SetMemberLocale(alice, "")
	fake.SetMemberTimeZone(alice, "")
	check(alice, "", "", nil)
}

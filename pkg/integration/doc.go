// Package integration is the Go SDK of BusyPeople integrations: services
// run outside BusyPeople that join workspaces as bots.
//
// A [Bot] serves what the server needs from an integration: its manifest
// (/manifest.json), its setup page (/setup, which exchanges the setup
// code for the installation's credentials and keeps them in a [Store])
// and, with [Webhook] delivery, its webhook (/events, which checks the
// signatures). Its handlers ([Bot.OnMention], [Bot.On], ...) receive the
// events, by webhook or over the realtime WebSocket ([Bot.Stream]), and
// answer through a [Client] of the REST API, which gets and renews the
// access tokens.
//
// The smallest integration answers "Hello, <name>!" when mentioned:
//
//	bot := integration.New(integration.Manifest{
//		Name:        "Hello",
//		Description: map[string]string{"en_US": "Says hello"},
//		HomepageURL: "https://hello.example.com",
//		TermsURL:    "https://hello.example.com/terms",
//		PrivacyURL:  "https://hello.example.com/privacy",
//		Publisher:   integration.Publisher{Name: "Hello Inc", Email: "dev@hello.example.com"},
//		Support:     integration.Support{Email: "help@hello.example.com"},
//		BaseURL:     "https://hello.example.com",
//		Scopes:      []integration.Scope{integration.ChatsRead, integration.ChatsWrite},
//	}, integration.FileStore("installations.json"))
//
//	bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
//		return m.Reply(ctx, "Hello, "+m.Author.Name+"!")
//	})
//
//	log.Fatal(http.ListenAndServe(":8080", bot))
//
// The module only depends on the standard library and
// github.com/gorilla/websocket. Package integrationtest fakes the server,
// to test an integration without one.
package integration

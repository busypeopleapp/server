// Package call takes an integration's bot into the calls it is invited to,
// and gives it the audio of each person who accepts it, apart from the
// others.
//
//	calls := call.Attend(bot, call.Options{
//		Reason:     map[string]string{"en_US": "I write the minutes of this call."},
//		PrivacyURL: map[string]string{"en_US": "https://bot.example.com/privacy"},
//	}, func(ctx context.Context, c *call.Call) {
//		for s := range c.Speakers() {
//			go transcribe(s)
//		}
//	})
//
// [Attend] joins every call the bot is invited to, whether someone invites
// it during the call or it attends the meeting, unless [Options.Accept]
// refuses it before anyone is asked for their audio; [Join] joins one. A
// [Call]
// renews its access, and comes back by itself after a lost connection,
// without a new invitation.
//
// The audio is Opus, as people's devices send it, on one timeline per
// call: every [Frame] has its place since the start, and holes are filled
// with silence, so that the speakers' audio stays aligned.
//
// It is a package of its own because it compiles a WebRTC library, which
// bots that take no part in calls do without.
package call

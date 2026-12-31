package chats

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// MessagesMetric are the metrics of the chat messages. See README.md.
// metrics: chats/messages
/*
ENUM(
sent_total       // counter[kind,chat_kind]: Messages sent, by kind (text, poll, voice, files or encrypted) and kind of chat (direct, group, channel or topic)
edited_total     // counter: Messages edited
deleted_total    // counter: Messages deleted
reactions_total  // counter[action]: Reactions to messages, by action: added or removed
actions_total    // counter: Callbacks of bots' messages used
).
*/
type MessagesMetric string

// FormsMetric are the metrics of the forms of bots. See README.md.
// metrics: chats/forms
/*
ENUM(
opened_total       // counter: Forms opened from the buttons of bots' messages
submissions_total  // counter[result]: Forms submitted, by result: sent (to the integration) or refused (a rule broken)
answers_total      // counter[result]: Answers of integrations to forms, by result: form, errors or done
timeouts_total     // counter: Forms whose integration did not answer in time
).
*/
type FormsMetric string

// CreationsMetric are the metrics of the chats themselves. See README.md.
// metrics: chats/chats
/*
ENUM(
created_total  // counter[kind]: Chats created, by kind: direct, group, channel or topic
).
*/
type CreationsMetric string

// CallsMetric are the metrics of the calls. See README.md.
// metrics: chats/calls
/*
ENUM(
started_total     // counter: Calls started
ended_total       // counter[reason]: Calls ended, by reason: empty, missed, declined, expired, initiator, admin or quota; counted once committed (right away in a caller's transaction, such as a broker handler's)
duration_seconds  // histogram(5,15,30,60,180,300,600,1800,3600,7200,14400): How long calls lasted, from their start to their end
active            // gaugefunc: Calls going on, on every instance; the same on every instance, read it with max()
).
*/
type CallsMetric string

// EmailsMetric are the metrics of the chat emails. See README.md.
// metrics: chats/emails
/*
ENUM(
digests_sent_total  // counter[mode]: Chat digest emails queued, by the recipient's mode: batched or daily
).
*/
type EmailsMetric string

// MLSMetric are the metrics of the MLS groups of the private chats, whose
// commits the chats store. See README.md.
// metrics: chats/mls
/*
ENUM(
commits_total   // counter[result]: MLS commits posted to private chats, by result: accepted, epoch_conflict (another commit took the epoch), generation_conflict (the group restarted) or refused (any other refusal)
restarts_total  // counter[reason]: MLS groups of private chats restarted in a new generation, no active member being left, by reason: identity_changed, member_left or stuck (found stuck at startup)
).
*/
type MLSMetric string

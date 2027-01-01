# forms

The forms that the buttons of a bot's messages open in BusyPeople: what they are made of, and every check. The [SDK](../README.md#forms) gives them to integrations, and the server uses the same code. It imports only the standard library.

## Usage

| Function                     | Does                                                                                                                                                             |
|------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Form.Validate()`            | Checks a form, but the scopes its pickers need. An `*InvalidError` lists everything wrong, each with its path (`groups[0].items[1].label: required`), up to 50   |
| `Parse(raw, max)`, `ParseAt` | The same on JSON, bounded in size. An unknown field is refused, to catch typing mistakes                                                                         |
| `Form.Check(Submission)`     | Checks what a person filled in: a `Result` with the values to give the integration, the rules broken by input, and the items picked, which the caller must check |
| `Form.Shown(values)`         | The inputs shown with these values                                                                                                                               |
| `Form.Visible(values)`       | The form with only what its conditions show with these values, texts and buttons included: what an app in Go draws                                               |
| `Form.ForApp()`              | The form as the apps get it, without its `Context`                                                                                                               |
| `Form.WithoutIcons()`        | The form without the icons of its buttons, for who does not know or show them                                                                                    |
| `Icon.Validate()`            | Checks an icon alone, such as the one of a message's button                                                                                                      |
| `ParseAnswer(raw)`           | Reads what an integration answers: another form, errors, or the end                                                                                              |

## Rules worth knowing

- A text of spaces only is empty. An empty input that is not required passes every rule and is left out of the values; a checkbox or a switch always has one.
- What is hidden (`visible_if`) is neither checked nor given, and counts as empty for the conditions that follow.
- A read-only input gives its own `value` back, whatever the app sends, and no rule applies to it.
- A button with `validate: false` skips the rules and the formats, not the types nor the length limit.
- An `icon`, on a `submit` or a `cancel`, is the name of a [Lucide](https://lucide.dev/icons) icon, on the `left` of the label or the `right`. Only the shape of the name is checked. It decorates: an app that does not know it shows the button without, and screen readers ignore it.
- Patterns are RE2 and must match the whole text. The apps that do not use this package leave them to the server: other languages read some expressions differently.
- `today` and `now` follow the time zone of `Submission.Now`.
- Sizes are those of the JSON without spaces nor needless escapes: a form encoded again, `<` written `\u003c` for example, stays valid.
- Broken rules are named as in `Rule`. `not_found`, `bot_access` and `unknown` cannot have a message of the form.

## The protocol's files

In [`protocol`](protocol), for the apps in other languages:

| File                         | Contents                                                                                                                           |
|------------------------------|------------------------------------------------------------------------------------------------------------------------------------|
| `bot-forms-v1.schema.json`   | The JSON Schema of a form and of an answer                                                                                         |
| `bot-forms-v1.examples.json` | Forms and answers to start from                                                                                                    |
| `bot-forms-v1.cases.json`    | Test cases to run in every app: forms and answers with the paths expected to be wrong, values with the rules expected to be broken |

The version stays 1 as long as an app that ignores what it does not know still shows a form rightly: the icons came without changing it.

In the cases, `refused_by_schema` tells whether the JSON Schema alone finds the mistake, and `server_only` marks the rules that apps leave to the server (`pattern`). The tests of this package run them all, and the server's check that the schema agrees.

## Dependencies

| Dependency       | Description |
|------------------|-------------|
| Standard library | JSON, RE2   |

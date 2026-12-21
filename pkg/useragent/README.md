# useragent

Reads the browser and the operating system from a `User-Agent` header, to name a session for a person ("Firefox on macOS") in the sessions list (`GET /users/me/sessions`). No dependency: a short list of known tokens, tried in order.

## Rules

- Only common browsers and systems are known. Anything else gives empty names, never an error.
- Browsers built on Chromium, and the iOS variants, also say `Chrome` or `Safari`: their own token is tried first (`Edg/`, `OPR/`, `SamsungBrowser/`, `CriOS/`, `FxiOS/`...).
- iOS says `like Mac OS X` and Android says `Linux`: they are tried before macOS and Linux.
- The desktop app is a Wails app: its user agent is the system web view's (WebKit on macOS and Linux, WebView2 on Windows) and names no app of its own. Its kind comes from the `X-BusyPeople-Client` header, not from here. The `Electron/` token is still read, for Electron browsers.

## API

| Identifier                     | Description                                         |
|--------------------------------|-----------------------------------------------------|
| `Info{Browser, OS string}`     | What a user agent tells; empty fields are unknown   |
| `Parse(userAgent string) Info` | Reads a user agent                                  |

## Usage

```go
info := useragent.Parse(sess.UserAgent)
// info.Browser == "Firefox", info.OS == "macOS"
```

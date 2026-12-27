package integrationtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// keyAdmin tells whether a member is an admin of the workspace.
const keyAdmin = "is_admin"

// settingsCode is what a settings code stands for.
type settingsCode struct {
	installation string
	admin        string
}

// SettingsRedirect is where the server sends the browser of a workspace
// admin who opens an integration's settings: the manifest's settings_url
// with a single-use code, the installation, the API's URL and the return
// URL. admin is the id of a member ([Server.AddMember]), made an admin of the
// workspace: see [Server.RevokeAdmin].
func (s *Server) SettingsRedirect(settingsURL, installation, admin string) string {
	code := randomToken()
	s.setMember(admin, map[string]any{keyAdmin: true})
	s.mtx.Lock()
	s.settingsCodes[code] = settingsCode{installation: installation, admin: admin}
	s.mtx.Unlock()
	return s.redirect(settingsURL, installation, code)
}

// RevokeAdmin takes a member's admin rights away: the settings codes they
// got are refused.
func (s *Server) RevokeAdmin(user string) {
	s.setMember(user, map[string]any{keyAdmin: false})
}

// ExpireSettings expires every settings code, as the server does after 5
// minutes.
func (s *Server) ExpireSettings() {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	clear(s.settingsCodes)
}

// redirect is a page of an integration with what the server adds to its
// query.
func (s *Server) redirect(page, installation, code string) string {
	sep := "?"
	if strings.Contains(page, "?") {
		sep = "&"
	}
	return page + sep + url.Values{
		"code": {code}, "installation": {installation}, "api_url": {s.URL}, "return_url": {s.returnURL(installation)},
	}.Encode()
}

// returnURL is the installation's page in the web app.
func (s *Server) returnURL(installation string) string {
	return s.URL + "/workspace/integrations/" + installation
}

// serveSettingsExchange trades a settings code for its admin, once: refused
// to another installation, which does not use it up, and once they no longer
// are an admin.
func (s *Server) serveSettingsExchange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body)
	s.mtx.Lock()
	code, ok := s.settingsCodes[body.Code]
	admin := s.members[code.admin]
	if ok = ok && code.installation == caller(r).ID && admin[keyAdmin] == true; ok {
		delete(s.settingsCodes, body.Code)
	}
	s.mtx.Unlock()
	if !ok {
		writeError(w, http.StatusBadRequest, "BadRequest")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":            code.admin,
		"name":               strings.TrimSpace(fmt.Sprint(admin["first_name"], " ", admin["last_name"])),
		keyEffectiveLocale:   admin[keyEffectiveLocale],
		keyEffectiveTimeZone: admin[keyEffectiveTimeZone],
		"return_url":         s.returnURL(code.installation),
	})
}

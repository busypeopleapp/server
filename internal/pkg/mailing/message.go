package mailing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// MessageDataLink represents a hyperlink with display text in a mail message.
type MessageDataLink struct {
	Text string `json:"text"`
	// Link is the link destination in mail.
	// If link starts with a /, it's a relative link, we return the full URL.
	// If link is a full URL, we validate it and return it as is.
	Link string `json:"link"`
}

// MessageLayout is the look of a mail.
type MessageLayout string

const (
	// LayoutLedger is the default look: a header, a title, then the
	// content on white, with hairlines between rows.
	LayoutLedger MessageLayout = ""
	// LayoutPass shows the workspace as a pass, for invitations: a dark
	// band with its initial and name, then the facts and the action.
	LayoutPass MessageLayout = "pass"
)

// ItemKind is the kind of a row of a mail, which sets its marker color.
type ItemKind string

// The kinds of rows.
const (
	ItemOther    ItemKind = ""
	ItemTask     ItemKind = "task"
	ItemReview   ItemKind = "review"
	ItemComment  ItemKind = "comment"
	ItemMention  ItemKind = "mention"
	ItemEvent    ItemKind = "event"
	ItemReminder ItemKind = "reminder"
	ItemMessage  ItemKind = "message"
)

// MessageWorkspace is the workspace a mail is about, in its header.
type MessageWorkspace struct {
	Name string `json:"name"`
	// Initial is the first letter of the name, upper case.
	Initial string `json:"initial"`
}

// MessageFact is a labelled value of a mail (who invited, when it
// expires).
type MessageFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
	// Mono sets the value in a monospace face (an address, a code).
	Mono bool `json:"mono,omitempty"`
}

// MessageItem is a row of a mail: something that happened.
type MessageItem struct {
	Kind ItemKind `json:"kind,omitempty"`
	// Text is the whole sentence; Subject, the part of it to stress (a
	// page name), when it contains it.
	Text    string `json:"text"`
	Subject string `json:"subject,omitempty"`
	// Key is a short reference shown as a chip (`APO-142`).
	Key string `json:"key,omitempty"`
	// Place is where it happened (a project, a chat); Excerpt, the start
	// of what was written.
	Place   string `json:"place,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
	// At is when it happened, ready to read in the recipient's time zone.
	At string `json:"at,omitempty"`
}

// MessageData holds the structured content of a mail message. The HTML
// and text bodies are both rendered from it.
type MessageData struct {
	Layout MessageLayout `json:"layout,omitempty"`
	// Lang is the language of the mail (`fr`), for the HTML.
	Lang        string            `json:"lang,omitempty"`
	PreviewText string            `json:"previewText"`
	Workspace   *MessageWorkspace `json:"workspace,omitempty"`
	// Label names the kind of mail in the corner of a pass
	// ("Invitation").
	Label string `json:"label,omitempty"`
	Title string `json:"title,omitempty"`
	// Lead is the line under the title.
	Lead  string        `json:"lead,omitempty"`
	Lines []string      `json:"lines,omitempty"`
	Facts []MessageFact `json:"facts,omitempty"`
	Items []MessageItem `json:"items,omitempty"`
	// More tells the rows left out ("+1 more update").
	More      string           `json:"more,omitempty"`
	Action    *MessageDataLink `json:"action"`
	Secondary *MessageDataLink `json:"secondary,omitempty"`
	// Choices are buttons of the same weight, above the action: the
	// answers to an invitation.
	Choices []MessageDataLink `json:"choices,omitempty"`
	// Notes are the small print under the actions (when a link expires,
	// what to do when the mail is unexpected).
	Notes []string `json:"notes,omitempty"`
	// Help is the page of the documentation about what the mail says, in its
	// language. Left out when it is sent if the instance's setting
	// `mailing.help_links` is off.
	Help *MessageDataLink `json:"help,omitempty"`
	// ButtonHelp introduces the action's link written out, for when the
	// button does not work.
	ButtonHelp string `json:"buttonHelp,omitempty"`
	// FooterNote is the first line of the footer (how often a digest
	// comes).
	FooterNote string `json:"footerNote,omitempty"`
	// LegalText tells who sends the mail: the instance's setting
	// `mailing.legal_text`, read when it is sent, never queued with it.
	// Empty, the line is left out.
	LegalText string `json:"-"`
	// ContactPreferences is where the reader chooses to get such mails;
	// empty when they cannot (they are always sent, or their reader has no
	// account).
	ContactPreferences MessageDataLink `json:"contactPreferences"`
	// Calendar is an iCalendar document (METHOD:PUBLISH) attached as
	// [CalendarFile], for the reader to add to their calendar app.
	Calendar string `json:"calendar,omitempty"`

	// Salutation, BeforeLines, AfterLines and GoodBye are the content of
	// mails queued before Title and Lines: [MessageData.prepare] turns
	// them into Lines and Notes.
	Salutation  string   `json:"salutation,omitempty"`
	BeforeLines []string `json:"beforeLines,omitempty"`
	AfterLines  []string `json:"afterLines,omitempty"`
	GoodBye     string   `json:"goodBye,omitempty"`
}

// Message represents an outgoing mail message with recipient, subject, and data.
type Message struct {
	// Recipient is the user the mail goes to; Address, the email address of
	// someone without an account. One of them, never both.
	Recipient  types.IDV7
	Address    string
	Workspace  types.NullIDV7
	Subject    string
	Data       *MessageData
	Expiration time.Time
	// Template names the kind of mail (`account_recover`...), for metrics:
	// a static name of `[a-z][a-z0-9_]*`.
	Template string

	dataBytes []byte
}

func (m *Message) validate() error {
	if err := m.validateTo(); err != nil {
		return err
	}
	if m.Workspace.Valid && m.Workspace.IDV7.Zero() {
		return errors.New("workspace is invalid")
	}

	subject := strings.TrimSpace(m.Subject)
	if subject == "" {
		return errors.New("subject is missing or empty")
	}
	m.Subject = subject

	if m.Expiration.IsZero() {
		return errors.New("expiration is missing")
	}

	if err := m.Data.validateLinks(); err != nil {
		return err
	}

	dat, err := json.Marshal(m.Data)
	if err != nil {
		return fmt.Errorf("failed to marshal mail data: %w", err)
	}
	m.dataBytes = dat

	return nil
}

// validateLinks checks and cleans the links of a mail.
func (d *MessageData) validateLinks() error {
	if d.ContactPreferences != (MessageDataLink{}) {
		if err := validateAndCleanLink(&d.ContactPreferences); err != nil {
			return fmt.Errorf("invalid contact preferences link: %w", err)
		}
	}

	if d.Action != nil {
		if err := validateAndCleanLink(d.Action); err != nil {
			return fmt.Errorf("invalid action link: %w", err)
		}
	}
	if d.Secondary != nil {
		if err := validateAndCleanLink(d.Secondary); err != nil {
			return fmt.Errorf("invalid secondary link: %w", err)
		}
	}
	if d.Help != nil {
		if err := validateAndCleanLink(d.Help); err != nil {
			return fmt.Errorf("invalid help link: %w", err)
		}
	}
	for n := range d.Choices {
		if err := validateAndCleanLink(&d.Choices[n]); err != nil {
			return fmt.Errorf("invalid choice link: %w", err)
		}
	}
	return nil
}

// validateTo checks who the mail goes to: a user, or an address alone (no
// name, no list).
func (m *Message) validateTo() error {
	if m.Address == "" {
		if m.Recipient.Zero() {
			return errors.New("user is invalid")
		}
		return nil
	}
	if !m.Recipient.Zero() {
		return errors.New("a mail goes to a user or to an address, not both")
	}
	if parsed, err := netmail.ParseAddress(m.Address); err != nil || parsed.Address != m.Address {
		return errors.New("address is invalid")
	}
	return nil
}

func validateAndCleanLink(l *MessageDataLink) error {
	if l == nil {
		return nil
	}
	text := strings.TrimSpace(l.Text)
	link := strings.TrimSpace(l.Link)
	if text == "" {
		return errors.New("link text is missing")
	}
	if link == "" {
		return errors.New("link URL is missing")
	}
	if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "/") {
		l.Link = link
		l.Text = text
		return nil
	}
	return errors.New("link is not an absolute or relative URL")
}

func (d *MessageData) prepare(ctx context.Context, i Settings, slug string) error {
	var err error
	d.upgrade()

	d.ContactPreferences.Link, err = toAbsoluteURL(ctx, i, slug, d.ContactPreferences.Link)
	if err != nil {
		return fmt.Errorf("failed to generate contact link: %w", err)
	}

	if d.Action != nil {
		d.Action.Link, err = toAbsoluteURL(ctx, i, slug, d.Action.Link)
		if err != nil {
			return fmt.Errorf("failed to generate action link: %w", err)
		}
	}
	if d.Secondary != nil {
		d.Secondary.Link, err = toAbsoluteURL(ctx, i, slug, d.Secondary.Link)
		if err != nil {
			return fmt.Errorf("failed to generate secondary link: %w", err)
		}
	}
	if d.Help != nil {
		d.Help.Link, err = toAbsoluteURL(ctx, i, slug, d.Help.Link)
		if err != nil {
			return fmt.Errorf("failed to generate help link: %w", err)
		}
	}
	for n := range d.Choices {
		d.Choices[n].Link, err = toAbsoluteURL(ctx, i, slug, d.Choices[n].Link)
		if err != nil {
			return fmt.Errorf("failed to generate choice link: %w", err)
		}
	}
	return nil
}

// upgrade turns the content of a mail queued before Title and Lines into
// them: the salutation and the lines before the action become Lines, the
// lines after it Notes.
func (d *MessageData) upgrade() {
	if d.Title != "" || len(d.Lines) > 0 || (d.Salutation == "" && len(d.BeforeLines) == 0) {
		return
	}
	if d.Salutation != "" {
		d.Lines = append(d.Lines, d.Salutation+",")
	}
	d.Lines = append(d.Lines, d.BeforeLines...)
	d.Notes = append(d.Notes, d.AfterLines...)
	d.Salutation, d.BeforeLines, d.AfterLines, d.GoodBye = "", nil, nil, ""
}

func toAbsoluteURL(ctx context.Context, i Settings, slug, link string) (string, error) {
	if strings.HasPrefix(link, "/") {
		scheme := "https"
		insecure, err := i.GetBool(ctx, settings.CommonCategory, settings.CommonInsecureMode)
		if err != nil {
			return "", fmt.Errorf("failed to get insecure mode setting: %w", err)
		}
		if insecure {
			scheme = "http"
		}
		domain, err := i.GetString(ctx, settings.CommonCategory, settings.CommonAppDomain)
		if err != nil {
			return "", fmt.Errorf("failed to get domain setting: %w", err)
		}
		// Without a workspace, links go to the instance admin UI, never
		// to the bare domain.
		if slug == "" {
			slug = workspaces.AdminSlug
		}
		return fmt.Sprintf("%s://%s.%s%s", scheme, slug, domain, link), nil
	}
	return link, nil
}

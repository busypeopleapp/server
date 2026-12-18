package i18n

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/gosimple/slug"
)

// POFile represents a parsed po file.
type POFile struct {
	Header   POHeader
	Messages []POMessage

	nplurals int
}

// POMessage represents a single message in a PO file.
type POMessage struct {
	MsgContext  string
	MsgID       string
	MsgIDPlural string
	MsgStr      []string
}

var msgstrRegex = regexp.MustCompile(`^msgstr\s*(?:\[\s*(.*)\s*\])?$`)

// PO file markers for gettext message parsing.
var (
	MsgIDMarker       = "msgid"
	MsgContextMarker  = "msgctxt"
	MsgIDPluralMarker = "msgid_plural"
)

// ParsePOFile parses a gettext PO file and returns the domain and the messages as a slice of POMessage.
//
//nolint:gocognit,funlen // Yes, it's complex
func ParsePOFile(reader io.Reader) (*POFile, error) {
	f := &POFile{
		nplurals: -1,
	}
	scanner := bufio.NewScanner(reader)

	var currentMessage *POMessage
	var currentKeyword string
	lastIndex := 0
	lineNbr := 0
	for scanner.Scan() {
		lineNbr++
		line := strings.TrimSpace(scanner.Text())

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		keyword, val, err := parseLine(line)
		if err != nil {
			return nil, fmt.Errorf("error at line %d: %w", lineNbr, err)
		}

		switch {
		case keyword == MsgIDMarker:
			if currentKeyword != MsgContextMarker || currentMessage == nil {
				if err = f.finalizeMessage(currentMessage); err != nil {
					return nil, err
				}
				currentMessage = &POMessage{}
			}
			currentKeyword = MsgIDMarker
			currentMessage.MsgID = val

		case keyword == MsgContextMarker:
			if currentMessage != nil {
				if err = f.finalizeMessage(currentMessage); err != nil {
					return nil, err
				}
			}
			currentMessage = &POMessage{}
			currentKeyword = MsgContextMarker
			currentMessage.MsgContext = val

		case keyword == MsgIDPluralMarker:
			if currentMessage == nil || currentMessage.MsgID == "" {
				return nil, fmt.Errorf("msgid_plural without msgid at line %d", lineNbr)
			}
			currentKeyword = MsgIDPluralMarker
			currentMessage.MsgIDPlural = val

		case strings.HasPrefix(keyword, "msgstr"):
			msgstrRes := msgstrRegex.FindStringSubmatch(keyword)
			if currentMessage == nil || len(msgstrRes) == 0 {
				continue
			}
			if msgstrRes[1] != "" {
				index, errParse := strconv.ParseUint(strings.TrimSpace(msgstrRes[1]), 10, 32)
				if errParse != nil {
					return nil, fmt.Errorf("invalid msgstr index at line %d: %w", lineNbr, errParse)
				}
				lastIndex = int(index)
			} else {
				lastIndex = 0
			}
			currentMessage.MsgStr = setValIndex(currentMessage.MsgStr, lastIndex, val)
			currentKeyword = "msgstr"

		case keyword == "":
			switch currentKeyword {
			case MsgContextMarker:
				currentMessage.MsgContext += val
			case MsgIDMarker:
				currentMessage.MsgID += val
			case MsgIDPluralMarker:
				currentMessage.MsgIDPlural += val
			case "msgstr":
				currentMessage.MsgStr = setValIndex(currentMessage.MsgStr, lastIndex, val)
			}

		default:
			return nil, fmt.Errorf("unknown keyword: %q at line %d", keyword, lineNbr)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading PO file: %w", err)
	}
	if err := f.finalizeMessage(currentMessage); err != nil {
		return nil, err
	}
	if f.nplurals == -1 {
		return nil, errors.New("file has no header")
	}

	return f, nil
}

func parseLine(line string) (string, string, error) {
	maxParts := 2
	parts := strings.SplitN(line, "\"", maxParts)
	if len(parts) < maxParts {
		return "", "", errors.New("missing value")
	}
	keyword := strings.TrimSpace(parts[0])
	value := "\"" + strings.TrimRightFunc(parts[1], unicode.IsSpace)

	if value == "" || value[len(value)-1] != '"' {
		return "", "", errors.New("unterminated string")
	}
	value, err := strconv.Unquote(value)
	if err != nil {
		return "", "", fmt.Errorf("bad quoting : %w", err)
	}
	return keyword, value, nil
}

func setValIndex(msgstr []string, index int, val string) []string {
	if len(msgstr) > index {
		msgstr[index] += val
		return msgstr
	}
	res := make([]string, index+1)
	copy(res, msgstr)
	res[index] += val
	return res
}

func (f *POFile) finalizeMessage(msg *POMessage) error {
	if msg == nil {
		return nil
	}
	if msg.MsgID == "" {
		if err := f.parseHeader(msg.MsgStr); err != nil {
			return fmt.Errorf("invalid header: %w", err)
		}
		return nil
	}
	if f.nplurals == -1 {
		return fmt.Errorf("header must be before message %q", msg.MsgID)
	}
	if msg.MsgIDPlural != "" && len(msg.MsgStr) > f.nplurals {
		return fmt.Errorf("message %q has %d plurals, should have %d", msg.MsgID, len(msg.MsgStr), f.nplurals)
	}
	f.Messages = append(f.Messages, *msg)
	return nil
}

func (f *POFile) parseHeader(val []string) error {
	if len(val) == 0 {
		return errors.New("is empty")
	}

	h := make(POHeader)

	if err := h.Parse(val[0]); err != nil {
		return fmt.Errorf("invalid header: %w", err)
	}
	entr, ok := h.Get("plural-forms")
	if !ok {
		return errors.New("missing Plural-Forms entry")
	}
	v, ok := entr.GetMeta("nplurals")
	if !ok {
		return errors.New("Plural-Forms entry has no nplurals meta entry")
	}
	nplurals, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return fmt.Errorf("invalid nplurals in Plural-Forms entry: %w", err)
	}
	f.Header = h
	f.nplurals = int(nplurals)
	return nil
}

// POHeader represents a header in a PO file.
// All keys are in canonical form, each word separated by a hyphen and lowercased.
type POHeader map[string]POHeaderEntry

// POHeaderEntry represents a header entry in a PO file.
type POHeaderEntry struct {
	// raw contains the raw entry, eg "1.0" or
	// an_entry;nplurals=2; plural=(n > 1);
	raw string
	// values are the simple value (eg []string{"an_entry"} in previous example).
	values []string
	// meta are the meta entries (eg map[string]string{"nplurals":"2", "plural":"(n > 1)"} in previous example).
	// All keys are in canonical form, each word separated by a hyphen and lowercased.
	meta map[string]string
}

// Get a header entry by name.
func (h POHeader) Get(name string) (POHeaderEntry, bool) {
	v, ok := h[canonicalPOHeaderKey(name)]
	return v, ok
}

// GetMeta returns an entry's meta by name.
func (he POHeaderEntry) GetMeta(name string) (string, bool) {
	v, ok := he.meta[canonicalPOHeaderKey(name)]
	return v, ok
}

// GetValues return entry's simple values.
func (he POHeaderEntry) GetValues() []string {
	res := make([]string, len(he.values))
	copy(res, he.values)
	return res
}

// GetRaw returns entry's raw value.
func (he POHeaderEntry) GetRaw() string {
	return he.raw
}

// Parse parses a header string.
func (h POHeader) Parse(val string) error {
	for key := range h {
		delete(h, key)
	}
	for part := range strings.SplitSeq(val, "\n") {
		h.parseLine(part)
	}
	return nil
}

func (h POHeader) parseLine(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	maxParts := 2
	parts := strings.SplitN(line, ":", maxParts)
	if len(parts) != maxParts {
		return
	}
	h.addProperty(parts[0], parts[1])
}

func (h POHeader) addProperty(name, value string) {
	name = canonicalPOHeaderKey(name)
	entry, ok := h[name]
	if !ok || entry.raw == "" {
		entry = POHeaderEntry{
			raw: value,
		}
	} else {
		entry.raw += ";" + value
	}
	for part := range strings.SplitSeq(value, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		maxParts := 2
		parts := strings.SplitN(part, "=", maxParts)
		if len(parts) == 1 {
			entry.values = append(entry.values, part)
			continue
		}
		if entry.meta == nil {
			entry.meta = make(map[string]string)
		}
		key := canonicalPOHeaderKey(parts[0])
		entry.meta[key] = strings.TrimSpace(parts[1])
	}
	h[name] = entry
}

func canonicalPOHeaderKey(key string) string {
	return slug.Make(strings.ToLower(strings.TrimSpace(key)))
}

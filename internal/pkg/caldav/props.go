package caldav

import (
	"encoding/xml"
	"strconv"

	"busypeople.tech/server/internal/pkg/calendars"
)

// resourceType names the DAV:resourcetype property.
const resourceType = "resourcetype"

// props are the properties of a resource, each read when asked: false
// when the resource has none.
func (r *request) props(t target, o *calendars.DavObject) map[xml.Name]func() (string, bool) {
	principal := href(r.href(target{kind: kindPrincipal}))
	has := func(v string) func() (string, bool) { return func() (string, bool) { return v, true } }
	props := map[xml.Name]func() (string, bool){
		{Space: nsDAV, Local: "current-user-principal"}: has(principal),
	}
	switch t.kind {
	case kindRoot, kindHome:
		props[xml.Name{Space: nsDAV, Local: resourceType}] = has("<d:collection/>")
	case kindPrincipal:
		props[xml.Name{Space: nsDAV, Local: resourceType}] = has("<d:principal/>")
		props[xml.Name{Space: nsDAV, Local: "displayname"}] = has(escapeString(r.acc.Email))
		props[xml.Name{Space: nsDAV, Local: "principal-URL"}] = has(principal)
		props[xml.Name{Space: nsCalDAV, Local: "calendar-home-set"}] = has(href(r.href(target{kind: kindHome})))
		props[xml.Name{Space: nsCalDAV, Local: "calendar-user-address-set"}] = has(
			href("mailto:"+r.acc.Email) + href("urn:uuid:"+r.acc.User.String()),
		)
	case kindCollection:
		r.collectionProps(props, t.collection, principal)
	case kindObject:
		props[xml.Name{Space: nsDAV, Local: resourceType}] = has("")
		props[xml.Name{Space: nsDAV, Local: "getetag"}] = has(escapeString(`"` + o.ETag + `"`))
		props[xml.Name{Space: nsDAV, Local: "getcontenttype"}] = has("text/calendar; charset=utf-8; component=vevent")
		props[xml.Name{Space: nsDAV, Local: "getcontentlength"}] = has(strconv.Itoa(len(o.Data)))
		props[xml.Name{Space: nsCalDAV, Local: "calendar-data"}] = has(escapeString(string(o.Data)))
	}
	return props
}

// collectionProps are the properties of a collection: read-only, events
// only; its sync token and ctag read it.
func (r *request) collectionProps(props map[xml.Name]func() (string, bool), name, principal string) {
	c, _ := r.collection(name)
	has := func(v string) func() (string, bool) { return func() (string, bool) { return v, true } }
	snapshot := func(value func(calendars.DavSnapshot) string) func() (string, bool) {
		return func() (string, bool) {
			s, err := r.snapshot(name)
			if err != nil {
				return "", false
			}
			return escapeString(value(s)), true
		}
	}
	props[xml.Name{Space: nsDAV, Local: resourceType}] = has("<d:collection/><c:calendar/>")
	props[xml.Name{Space: nsDAV, Local: "displayname"}] = has(escapeString(c.DisplayName))
	props[xml.Name{Space: nsDAV, Local: "owner"}] = has(principal)
	props[xml.Name{Space: nsDAV, Local: "current-user-privilege-set"}] = has(
		"<d:privilege><d:read/></d:privilege><d:privilege><d:read-current-user-privilege-set/></d:privilege>",
	)
	props[xml.Name{Space: nsDAV, Local: "supported-report-set"}] = has(
		"<d:supported-report><d:report><c:calendar-multiget/></d:report></d:supported-report>" +
			"<d:supported-report><d:report><c:calendar-query/></d:report></d:supported-report>" +
			"<d:supported-report><d:report><d:sync-collection/></d:report></d:supported-report>",
	)
	props[xml.Name{Space: nsCalDAV, Local: "supported-calendar-component-set"}] = has(`<c:comp name="VEVENT"/>`)
	props[xml.Name{Space: nsCS, Local: "getctag"}] = snapshot(func(s calendars.DavSnapshot) string { return s.CTag })
	props[xml.Name{Space: nsDAV, Local: "sync-token"}] = snapshot(
		func(s calendars.DavSnapshot) string { return s.Token },
	)
	props[xml.Name{Space: nsApple, Local: "calendar-color"}] = func() (string, bool) {
		return escapeString(c.Color), c.Color != ""
	}
}

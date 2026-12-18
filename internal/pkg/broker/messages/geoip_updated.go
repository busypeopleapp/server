package messages

// GeoIPUpdated is published on the settings channel (fanout) when a new
// GeoIP database was stored in the default storage: every instance reloads
// it from there.
type GeoIPUpdated struct {
	// Source is where the database came from: geoacumen or maxmind.
	Source string `json:"source"`
	// Version is the source's version of the file (ETag or Last-Modified).
	Version string `json:"version,omitempty"`
}

// NewGeoIPUpdated creates a GeoIPUpdated message.
func NewGeoIPUpdated(source, version string) Message {
	return &GeoIPUpdated{Source: source, Version: version}
}

// GetType returns the type of the message.
func (m *GeoIPUpdated) GetType() Type {
	return TypeGeoIPUpdated
}

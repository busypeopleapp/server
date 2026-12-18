package i18n

// here for generation of test fixtures in po, does nothing, but do not remove it
// as it will make load_test.go fails.
func testExtractableStrings() {
	// @gettext:Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.Get("single message static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetD("test domain", "single message static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetN("plural message static", "plural message static 2", 1)
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetC("test context", "single message static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetCN("test context", "plural message static", "plural message static 2", 1)
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetDC("test domain", "test context", "single message static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetDN("test domain", "plural message static", "plural message static 2", 1)
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	DefaultLocale.GetDCN("test domain", "test context", "plural message static", "plural message static 2", 1)
	// @gettext:Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.Errorf("single error static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfD("test domain", "single error static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfN("plural error static", "plural error static 2", 1)
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfC("test context", "single error static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfCN("test context", "plural error static", "plural error static 2", 1)
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfDC("test domain", "test context", "single error static")
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfDN("test domain", "plural error static", "plural error static 2", 1)
	// @gettext: Do not remove or change this value
	// @gettext-flags: test
	_ = DefaultLocale.ErrorfDCN("test domain", "test context", "plural error static", "plural error static 2", 1)
}

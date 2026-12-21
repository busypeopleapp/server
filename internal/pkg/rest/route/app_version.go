package route

// WithAnyAppVersion lets apps older than the instance's minimum version
// call the route (see the appversion middleware): the routes an app needs
// to tell its user to update it, and to sign out.
func WithAnyAppVersion() Option {
	return func(opts *Options) error {
		opts.AnyAppVersion = true
		return nil
	}
}

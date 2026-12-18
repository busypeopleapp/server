package signin

// ProviderOutput is a provider's state on the instance.
type ProviderOutput struct {
	Provider    string `json:"provider"     description:"Provider identifier"                                           example:"google" validate:"required"`
	Name        string `json:"name"         description:"Provider name"                                                 example:"Google" validate:"required"`
	Enabled     bool   `json:"enabled"      description:"Whether its switch (auth.methods.<provider>) is on"`
	Configured  bool   `json:"configured"   description:"Whether its credentials are set: it is offered only with both"`
	CallbackURL string `json:"callback_url" description:"The redirect URL to register at the provider"                                   validate:"required"`
}

// ProvidersOutput lists the providers, in display order.
type ProvidersOutput struct {
	List []ProviderOutput `json:"list" validate:"required"`
}

// LinkOutput is where the browser goes next.
type LinkOutput struct {
	StartURL string `json:"start_url" description:"Where the browser goes (a top-level navigation), within two minutes" validate:"required"`
}

package config

// AstrumConfig contains only the independently managed output repository and
// credential reference. Component input settings never inherit these fields.
type AstrumConfig struct {
	Endpoint   string
	Repository string
	AuthMode   string
	Username   string
	SecretRef  string
}

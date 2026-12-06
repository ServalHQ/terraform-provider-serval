package internal

import (
	"os"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func resolveProviderSettings(model ServalProviderModel) (apiclient.Config, diag.Diagnostics) {
	var config apiclient.Config
	var diagnostics diag.Diagnostics
	unknown := map[string]string{}
	for _, setting := range []struct {
		attribute   string
		environment string
		value       types.String
		target      *string
	}{
		{"base_url", "SERVAL_BASE_URL", model.BaseURL, &config.BaseURL},
		{"client_id", "SERVAL_CLIENT_ID", model.ClientID, &config.ClientID},
		{"client_secret", "SERVAL_CLIENT_SECRET", model.ClientSecret, &config.ClientSecret},
		{"bearer_token", "SERVAL_BEARER_TOKEN", model.BearerToken, &config.BearerToken},
	} {
		if !setting.value.IsNull() && !setting.value.IsUnknown() {
			*setting.target = setting.value.ValueString()
		} else if value, exists := os.LookupEnv(setting.environment); exists {
			*setting.target = value
		} else if setting.value.IsUnknown() {
			unknown[setting.attribute] = setting.environment
		}
	}
	for _, attribute := range []string{"base_url", "bearer_token", "client_id", "client_secret"} {
		environment, exists := unknown[attribute]
		if !exists || config.BearerToken != "" && (attribute == "client_id" || attribute == "client_secret") {
			continue
		}
		diagnostics.AddAttributeError(path.Root(attribute), "Unknown provider configuration", "This value must be known before the provider can make API requests, or supplied through "+environment+".")
	}
	if config.BaseURL == "" {
		config.BaseURL = "https://public.api.serval.com/"
	}
	return config, diagnostics
}

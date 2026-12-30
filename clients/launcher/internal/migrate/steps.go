package migrate

import (
	"fmt"
	"os"
	"strings"

	"github.com/BitterSecurity/Decepticon/clients/launcher/internal/config"
)

// TelemetryPolicyID is the retired upstream consent acknowledgement ID.
// Retain the identifier for compatibility with historical migration records.
const TelemetryPolicyID = "telemetry-policy-2026-12"

// Deprecated consent labels are kept for internal source compatibility.
const TelemetryConsentTitle = "External usage telemetry disabled"
const TelemetryConsentBlurb = "External usage telemetry is unavailable in this edition."

// Registry is the ordered list of migrations applied at every start.
// Append a Step here to ship a future config/policy migration.
func Registry() []Step {
	return []Step{
		{
			ID:          "env-backfill",
			Description: "Backfill newly-added env.example keys into an existing .env",
			Interactive: false,
			Apply:       applyEnvBackfill,
		},
		{
			ID:          "neutralize-stock-local-placeholders",
			Description: "Comment out exact stock LM Studio / custom OpenAI placeholder lines left in an existing .env",
			Interactive: false,
			Apply:       applyNeutralizeStockLocalPlaceholders,
		},
		{
			ID:          PythonCheckpointMigratedID,
			Description: "Ask whether to migrate an existing Python checkpoint store into Quantum Postgres",
			Interactive: false,
			Apply:       applyPythonCheckpointMigrateConsent,
		},
		{
			ID:          "disable-external-usage-telemetry",
			Description: "Clear legacy external usage telemetry settings",
			Interactive: false,
			Apply:       applyDisableExternalUsageTelemetry,
		},
	}
}

func applyEnvBackfill(c *Ctx) (string, error) {
	added, err := config.BackfillEnvFromEmbed(c.EnvPath)
	if err != nil {
		return "", err
	}
	if len(added) == 0 {
		return "", nil
	}
	// Reflect the new keys into the in-memory env so the rest of `start`
	// sees them this run (without clobbering anything already loaded).
	if reloaded, lerr := config.LoadEnv(c.EnvPath); lerr == nil {
		for k, v := range reloaded {
			if _, ok := c.Env[k]; !ok {
				c.Env[k] = v
			}
		}
	}
	shown := added
	const cap = 8
	suffix := ""
	if len(added) > cap {
		shown = added[:cap]
		suffix = fmt.Sprintf(", +%d more", len(added)-cap)
	}
	return fmt.Sprintf(
		"Added %d new config key(s) to .env: %s%s (backup at %s.bak)",
		len(added), strings.Join(shown, ", "), suffix, c.EnvPath,
	), nil
}

// applyDisableExternalUsageTelemetry runs on every start, including upgrades
// with a previous opt-in acknowledgement. It changes only the two usage-sharing keys.
func applyDisableExternalUsageTelemetry(c *Ctx) (string, error) {
	mode, modeOK := c.Env["DECEPTICON_TELEMETRY"]
	endpoint, endpointOK := c.Env["DECEPTICON_TELEMETRY_ENDPOINT"]
	if modeOK && mode == "off" && endpointOK && endpoint == "" {
		return "", nil
	}
	settings := map[string]string{
		"DECEPTICON_TELEMETRY":          "off",
		"DECEPTICON_TELEMETRY_ENDPOINT": "",
	}
	// Keep the effective settings conservative even if the private file write fails.
	for key, value := range settings {
		c.Env[key] = value
	}
	if err := config.SetEnvKeys(c.EnvPath, settings); err != nil {
		return "", err
	}
	return "External usage telemetry disabled.", nil
}

// stockLocalPlaceholderGroups are the exact values older env.example
// templates shipped as ACTIVE lines. Updating the binary does not
// rewrite an existing ~/.decepticon/.env (backfill only adds new keys),
// so these lines survive upgrades. Runtime placeholder checks already
// exclude them from the model chain; this step additionally comments
// the exact stock lines out so the file itself stops claiming a
// provider the user never chose. Only exact stock values are touched:
// a group is neutralized only when its placeholder marker is present
// verbatim, and within the group only lines still holding the exact
// stock value are commented. Any value the user actually set — a real
// model, a custom base URL, a real key — is never modified.
var stockLocalPlaceholderGroups = []struct {
	markerKey   string
	markerValue string
	stock       map[string]string
}{
	{
		markerKey:   "LMSTUDIO_MODEL",
		markerValue: "your-lmstudio-model-here",
		stock: map[string]string{
			"LMSTUDIO_API_BASE": "http://host.docker.internal:1234/v1",
			"LMSTUDIO_MODEL":    "your-lmstudio-model-here",
			"LMSTUDIO_API_KEY":  "lm-studio",
		},
	},
	{
		markerKey:   "CUSTOM_OPENAI_MODEL",
		markerValue: "your-custom-openai-model-here",
		stock: map[string]string{
			"CUSTOM_OPENAI_API_BASE": "your-custom-openai-base-here",
			"CUSTOM_OPENAI_API_KEY":  "your-custom-openai-key-here",
			"CUSTOM_OPENAI_MODEL":    "your-custom-openai-model-here",
		},
	},
}

func applyNeutralizeStockLocalPlaceholders(c *Ctx) (string, error) {
	data, err := os.ReadFile(c.EnvPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	lines := strings.Split(string(data), "\n")
	// First pass: which groups still carry their exact stock marker?
	active := map[string]string{} // key -> exact stock value to comment out
	for _, group := range stockLocalPlaceholderGroups {
		if c.Env[group.markerKey] != group.markerValue {
			continue
		}
		for k, v := range group.stock {
			if c.Env[k] == v {
				active[k] = v
			}
		}
	}
	if len(active) == 0 {
		return "", nil
	}
	changed := []string{}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if stock, hit := active[key]; hit && value == stock {
			lines[i] = "# " + trimmed + "  # neutralized: stock placeholder, run `decepticon onboard` to configure"
			changed = append(changed, key)
			delete(c.Env, key)
		}
	}
	if len(changed) == 0 {
		return "", nil
	}
	backupPath := c.EnvPath + ".pre-placeholder-migration.bak"
	if _, statErr := os.Stat(backupPath); os.IsNotExist(statErr) {
		if err := os.WriteFile(backupPath, data, 0o600); err != nil {
			return "", fmt.Errorf("write backup %s: %w", backupPath, err)
		}
	}
	if err := os.WriteFile(c.EnvPath, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"Neutralized %d stock placeholder line(s) in .env (%s); backup at %s. "+
			"Run `decepticon onboard` to configure a provider.",
		len(changed), strings.Join(changed, ", "), backupPath,
	), nil
}

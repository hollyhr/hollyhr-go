// Code generated from openapi/openapi.v1.yaml by HollyHR; DO NOT EDIT.

package hollyhr

// OpenAPIVersion is the version declared in openapi/openapi.v1.yaml.
const OpenAPIVersion = "1.0.0"

// GeneratorVersion is the pinned OpenAPI Generator version used to build the generated subpackage.
const GeneratorVersion = "7.28.0"

// WebhookEventTypes lists the documented HollyHR v1 webhook event names.
// Integrations should treat unknown future event names gracefully.
var WebhookEventTypes = []string{
	"person.created",
	"person.updated",
	"person.starting_soon",
	"person.started",
	"person.leaving_soon",
	"person.left",
	"person.ended",
	"person.reactivated",
	"time_off.created",
	"time_off.updated",
	"time_off.approved",
	"time_off.declined",
	"time_off.cancelled",
	"time_off_category.created",
	"time_off_category.updated",
	"time_off_category.archived",
	"time_off_settings.updated",
	"org_unit.created",
	"org_unit.updated",
	"org_unit.archived",
	"org_unit.reactivated",
	"working_pattern.created",
	"working_pattern.updated",
	"working_pattern.archived",
	"document.signed",
	"document.declined",
	"onboarding.completed",
	"webhook.test",
}

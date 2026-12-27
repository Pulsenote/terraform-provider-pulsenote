package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

// Some arguments are accepted by the API on create and never returned: webhook
// URLs and bot tokens (credentials, stored encrypted) and, for lack of a
// field in the read model, a few plain ones such as an alert channel's e-mail
// list. The provider keeps what the configuration said in state and cannot
// see drift on them.
//
// There is no update endpoint for these resources, so a change replaces the
// resource — except when the state holds nothing yet, which is the case right
// after `terraform import`. Replacing an imported resource only because the
// import could not read a secret would delete and recreate it (a new id, a new
// signing secret), so the first apply after an import just records the value
// in state, with no API call.

const writeOnlyNote = " The API never returns it, so Terraform cannot detect a change made outside Terraform. After `terraform import` the first apply only records the configured value in state; later changes replace the resource."

func replaceUnlessStateNull() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		},
		"Replaces the resource when the value changes, unless the state has no value yet (after an import).",
		"Replaces the resource when the value changes, unless the state has no value yet (after an import).",
	)
}

func replaceListUnlessStateNull() planmodifier.List {
	return listplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		},
		"Replaces the resource when the value changes, unless the state has no value yet (after an import).",
		"Replaces the resource when the value changes, unless the state has no value yet (after an import).",
	)
}

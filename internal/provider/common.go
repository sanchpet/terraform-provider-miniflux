package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

// baseResource carries the API client shared by every resource.
type baseResource struct{ client *miniflux.Client }

func (r *baseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*miniflux.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	r.client = client
}

// confirmAPI guards the "404 means deleted" rule: an endpoint with a wrong path
// answers 404 to everything, which must not read as every object being gone.
func (r *baseResource) confirmAPI(ctx context.Context) error {
	if _, err := r.client.MeContext(ctx); err != nil {
		return fmt.Errorf("the server answered 404, and checking that it is Miniflux failed too; check `endpoint`: %w", err)
	}
	return nil
}

// normalizeText undoes the CRLF line endings that browsers put into values saved
// from a textarea in the web page.
func normalizeText(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// textValue reads a text setting. A value that differs from the known one only in
// line endings is the same value: either side may carry CRLF.
func textValue(known types.String, server string) types.String {
	server = normalizeText(server)
	if !known.IsNull() && !known.IsUnknown() && normalizeText(known.ValueString()) == server {
		return known
	}
	return types.StringValue(server)
}

// entryRuleFormat rejects what listToRules could not round-trip. The server
// validates field names and expressions.
var entryRuleFormat = regexp.MustCompile(`^[A-Za-z]+=[^\r\n]+$`)

func entryRuleValidators() []validator.List {
	return []validator.List{listvalidator.ValueStringsAre(
		stringvalidator.RegexMatches(entryRuleFormat, "must be a single `Field=regex` rule without line breaks"),
	)}
}

// rulesToList splits the API's newline-separated entry filter rules.
func rulesToList(rules string) types.List {
	elems := []attr.Value{}
	for line := range strings.SplitSeq(normalizeText(rules), "\n") {
		if line != "" {
			elems = append(elems, types.StringValue(line))
		}
	}
	return types.ListValueMust(types.StringType, elems)
}

// listToRules is the inverse of rulesToList.
func listToRules(list types.List) string {
	lines := make([]string, 0, len(list.Elements()))
	for _, elem := range list.Elements() {
		if s, ok := elem.(types.String); ok {
			lines = append(lines, s.ValueString())
		}
	}
	return strings.Join(lines, "\n")
}

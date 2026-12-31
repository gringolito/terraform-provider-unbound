package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const maxDomainNameLength = 253

var domainNamePattern = regexp.MustCompile(
	`^(?:[A-Za-z0-9_](?:[A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?\.)*[A-Za-z0-9_](?:[A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?\.?$`)

func validDomainName(name string) bool {
	return len(strings.TrimSuffix(name, ".")) <= maxDomainNameLength && domainNamePattern.MatchString(name)
}

// canonicalDomainName is how the service writes a name.
func canonicalDomainName(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}

// domainNameType is a string whose values are equal when they name the same domain.
type domainNameType struct {
	basetypes.StringType
}

func (t domainNameType) String() string { return "domainNameType" }

func (t domainNameType) Equal(o attr.Type) bool {
	_, ok := o.(domainNameType)

	return ok
}

func (t domainNameType) ValueType(context.Context) attr.Value { return domainName{} }

func (t domainNameType) ValueFromString(
	_ context.Context, value basetypes.StringValue,
) (basetypes.StringValuable, diag.Diagnostics) {
	return domainName{value}, nil
}

func (t domainNameType) ValueFromTerraform(ctx context.Context, value tftypes.Value) (attr.Value, error) {
	base, err := t.StringType.ValueFromTerraform(ctx, value)
	if err != nil {
		return nil, err
	}

	text, ok := base.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", base)
	}

	return domainName{text}, nil
}

type domainName struct {
	basetypes.StringValue
}

func (v domainName) Type(context.Context) attr.Type { return domainNameType{} }

func (v domainName) Equal(o attr.Value) bool {
	other, ok := o.(domainName)

	return ok && v.StringValue.Equal(other.StringValue)
}

func (v domainName) StringSemanticEquals(
	_ context.Context, other basetypes.StringValuable,
) (bool, diag.Diagnostics) {
	name, ok := other.(domainName)

	return ok && canonicalDomainName(v.ValueString()) == canonicalDomainName(name.ValueString()), nil
}

func (v domainName) ValidateAttribute(
	_ context.Context, req xattr.ValidateAttributeRequest, resp *xattr.ValidateAttributeResponse,
) {
	if v.IsNull() || v.IsUnknown() || validDomainName(v.ValueString()) {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Invalid domain name", invalidDomainName(v.ValueString()))
}

func invalidDomainName(name string) string {
	return fmt.Sprintf("%q isn't accepted. Use labels of letters, digits, hyphens and underscores, separated by "+
		"dots, that don't start or end with a hyphen. The root zone isn't accepted.", name)
}

// keepDomainName plans the value in the state when the configuration only spells it another way, so
// that respelling a name, or importing it, changes nothing.
type keepDomainName struct{}

func (keepDomainName) Description(context.Context) string {
	return "Keeps the state's spelling of an unchanged domain name."
}

func (m keepDomainName) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (keepDomainName) PlanModifyString(
	_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.IsNull() {
		return
	}

	if canonicalDomainName(req.StateValue.ValueString()) == canonicalDomainName(req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

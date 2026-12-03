package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

// teamAccessProjectModel is one project of a project assignment in a data source.
type teamAccessProjectModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func projectScopeAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: "Project access scope: `all` for every project in the team, or `selected` for the projects in `project_ids`.",
		Validators:  enum("all", "selected"),
	}
}

func projectAccessIDsAttribute() schema.SetAttribute {
	return schema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "IDs of the projects that the person can access. Set this argument only when `project_scope` is `selected`. An empty set selects no projects.",
		Validators:  []validator.Set{setvalidator.SizeAtMost(1000)},
	}
}

// projectAccessIDs returns the planned project IDs. A null set is nil, so the
// request leaves out project_ids. A known set is never nil, so an empty set is
// sent as an empty list.
func projectAccessIDs(ctx context.Context, value types.Set, diags *diag.Diagnostics) []string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	projectIDs := []string{}
	diags.Append(value.ElementsAs(ctx, &projectIDs, false)...)
	if projectIDs == nil {
		projectIDs = []string{}
	}
	return projectIDs
}

// projectAccessIDsValue maps the projects of an assignment to a set of IDs. An
// empty project list keeps a null value, because the configuration leaves out
// project_ids for the `all` scope.
func projectAccessIDsValue(access lettermint.TeamMemberProjectAccessData, previous types.Set) types.Set {
	if len(access.Projects) == 0 && (previous.IsNull() || previous.IsUnknown()) {
		return types.SetNull(types.StringType)
	}
	elements := make([]attr.Value, 0, len(access.Projects))
	for _, project := range access.Projects {
		elements = append(elements, types.StringValue(project.ID))
	}
	return types.SetValueMust(types.StringType, elements)
}

func teamAccessProjects(access lettermint.TeamMemberProjectAccessData) []teamAccessProjectModel {
	projects := make([]teamAccessProjectModel, 0, len(access.Projects))
	for _, project := range access.Projects {
		projects = append(projects, teamAccessProjectModel{ID: stringValue(project.ID), Name: stringValue(project.Name)})
	}
	return projects
}

// sameEmail reports whether the API returned the configured address. It ignores
// case and surrounding whitespace, so a normalized address does not show a
// change that would make Terraform send the invitation to the same person again.
func sameEmail(configured types.String, returned string) bool {
	if configured.IsNull() || configured.IsUnknown() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(configured.ValueString()), strings.TrimSpace(returned))
}

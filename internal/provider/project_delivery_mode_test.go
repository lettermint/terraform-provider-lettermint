package provider

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestProjectDeliveryMode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const sandbox = `{"id":"project-1","name":"App","delivery_mode":"sandbox"}`
	const live = `{"id":"project-1","name":"App","delivery_mode":"live"}`
	client, calls := trackingDomainTestClient(t,
		trackingDomainAPIResponse{http.StatusCreated, `{"data":` + sandbox + `,"api_token":"test-token"}`},
		trackingDomainAPIResponse{http.StatusOK, `{"data":` + live + `}`},
		trackingDomainAPIResponse{http.StatusOK, sandbox},
		trackingDomainAPIResponse{http.StatusOK, `{"data":` + sandbox + `}`},
	)
	r := &projectResource{client: client}
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	plan := func(mode types.String) tfsdk.Plan {
		p := tfsdk.Plan{Schema: schema.Schema}
		if diags := p.Set(ctx, projectResourceModel{Name: types.StringValue("App"), DeliveryMode: mode}); diags.HasError() {
			t.Fatal(diags)
		}
		return p
	}
	check := func(state tfsdk.State, mode string) {
		t.Helper()
		var model projectResourceModel
		if diags := state.Get(ctx, &model); diags.HasError() {
			t.Fatal(diags)
		}
		if model.DeliveryMode.ValueString() != mode || model.ID.ValueString() != "project-1" || model.APIToken.ValueString() != "test-token" {
			t.Fatalf("unexpected state after %s", (*calls)[len(*calls)-1].method)
		}
	}
	create := resource.CreateResponse{State: tfsdk.State{Schema: schema.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan(types.StringValue("sandbox"))}, &create)
	if create.Diagnostics.HasError() {
		t.Fatal(create.Diagnostics)
	}
	check(create.State, "sandbox")
	if call := (*calls)[0]; call.method != http.MethodPost || call.body["delivery_mode"] != "sandbox" {
		t.Fatalf("create = %#v", call)
	}

	update := func(state tfsdk.State, config, planned types.String) tfsdk.State {
		t.Helper()
		resp := resource.UpdateResponse{State: state}
		r.Update(ctx, resource.UpdateRequest{
			State: state, Plan: plan(planned), Config: tfsdk.Config{Schema: schema.Schema, Raw: plan(config).Raw},
		}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		return resp.State
	}
	state := update(create.State, types.StringValue("live"), types.StringValue("live"))
	check(state, "live")
	if call := (*calls)[1]; call.method != http.MethodPut || call.body["delivery_mode"] != "live" {
		t.Fatalf("update = %#v", call)
	}

	// A change in the dashboard must be visible after refresh.
	read := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &read)
	if read.Diagnostics.HasError() {
		t.Fatal(read.Diagnostics)
	}
	check(read.State, "sandbox")

	// Even if the plan contains the old mode, an unconfigured update must omit it.
	check(update(read.State, types.StringNull(), types.StringValue("sandbox")), "sandbox")
	if _, ok := (*calls)[3].body["delivery_mode"]; ok {
		t.Error("unconfigured mode sent during update")
	}
}

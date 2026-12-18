package provider

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestWebhookDeliveryModeFilter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	schema := webhookResourceSchema()
	remote := map[string]any{
		"id": testWebhookID, "route_id": testRouteID, "scope": "route",
		"name": "Events", "url": "https://example.com/events", "events": []string{"message.delivered"}, "enabled": true,
	}
	var body map[string]any
	client := dataSourceClient(t, func(req *http.Request) (*http.Response, error) {
		switch req.Method {
		case http.MethodGet:
			return apiResponse(req, http.StatusOK, remote)
		case http.MethodPost, http.MethodPut:
			body = requestJSON(req)
			if filter, ok := body["delivery_mode_filter"]; ok {
				remote["delivery_mode_filter"] = filter
			}
			result := cloneMap(remote)
			status := http.StatusOK
			if req.Method == http.MethodPost {
				status = http.StatusCreated
				result["secret"] = "whsec_test"
			}
			return apiResponse(req, status, map[string]any{"data": result})
		default:
			t.Fatalf("unexpected method %s", req.Method)
			return nil, nil
		}
	})
	r := &webhookResource{client: client}
	plan := func(filter types.String) tfsdk.Plan {
		t.Helper()
		p := tfsdk.Plan{Schema: schema}
		model := webhookResourceModel{
			RouteID: types.StringValue(testRouteID), Name: types.StringValue("Events"), URL: types.StringValue("https://example.com/events"),
			Events:    types.ListValueMust(types.StringType, []attr.Value{types.StringValue("message.delivered")}),
			BasicAuth: types.ObjectNull(webhookBasicAuthTypes()), DeliveryModeFilter: filter,
		}
		if d := p.Set(ctx, &model); d.HasError() {
			t.Fatal(d)
		}
		return p
	}
	check := func(state tfsdk.State, filter, secret string) {
		t.Helper()
		var got webhookResourceModel
		if d := state.Get(ctx, &got); d.HasError() {
			t.Fatal(d)
		}
		if got.ID.ValueString() != testWebhookID || got.DeliveryModeFilter.ValueString() != filter || got.Secret.ValueString() != secret {
			t.Fatalf("unexpected webhook ID, filter or secret, expected filter %q", filter)
		}
	}
	sandbox := plan(types.StringValue("sandbox"))
	created := resource.CreateResponse{State: tfsdk.State{Schema: schema}}
	r.Create(ctx, resource.CreateRequest{Plan: sandbox, Config: tfsdk.Config{Schema: schema, Raw: sandbox.Raw}}, &created)
	if created.Diagnostics.HasError() {
		t.Fatal(created.Diagnostics)
	}
	check(created.State, "sandbox", "whsec_test")
	if body["delivery_mode_filter"] != "sandbox" {
		t.Fatal("missing sandbox filter on create")
	}

	update := func(state tfsdk.State, configured, planned types.String) tfsdk.State {
		t.Helper()
		body = nil
		resp := resource.UpdateResponse{State: state}
		r.Update(ctx, resource.UpdateRequest{
			State: state, Plan: plan(planned), Config: tfsdk.Config{Schema: schema, Raw: plan(configured).Raw},
		}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		if body == nil {
			t.Fatal("no webhook update")
		}
		return resp.State
	}
	both := types.StringValue("both")
	check(update(created.State, both, both), "both", "whsec_test")
	if body["delivery_mode_filter"] != "both" {
		t.Fatal("missing both filter on update")
	}

	// An import reads the current filter without recovering the signing secret.
	remote["delivery_mode_filter"] = "sandbox"
	imported := resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: testWebhookID}, &imported)
	if imported.Diagnostics.HasError() {
		t.Fatal(imported.Diagnostics)
	}
	read := resource.ReadResponse{State: imported.State}
	r.Read(ctx, resource.ReadRequest{State: imported.State}, &read)
	if read.Diagnostics.HasError() {
		t.Fatal(read.Diagnostics)
	}
	check(read.State, "sandbox", "")

	// A computed value in the plan does not mean the user configured the filter.
	check(update(read.State, types.StringNull(), types.StringValue("sandbox")), "sandbox", "")
	if _, ok := body["delivery_mode_filter"]; ok {
		t.Fatal("sent a filter for an unmanaged webhook")
	}

	ds := &webhookDataSource{client: client}
	var dsSchema datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &dsSchema)
	config := webhookDataSourceModel{ID: types.StringValue(testWebhookID), Events: types.ListNull(types.StringType)}
	data := datasource.ReadResponse{State: tfsdk.State{Schema: dsSchema.Schema}}
	ds.Read(ctx, datasource.ReadRequest{Config: dataSourceConfig(t, dsSchema.Schema, &config)}, &data)
	if data.Diagnostics.HasError() {
		t.Fatal(data.Diagnostics)
	}
	var got webhookDataSourceModel
	if d := data.State.Get(ctx, &got); d.HasError() {
		t.Fatal(d)
	}
	if got.DeliveryModeFilter.ValueString() != "sandbox" {
		t.Fatal("data source did not return sandbox filter")
	}
}

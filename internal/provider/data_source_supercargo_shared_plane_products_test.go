package provider

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func newSharedPlaneProductsTestConfigModel(domain, provisioningState, projectID types.String) supercargoSharedPlaneProductsDataSourceModel {
	return supercargoSharedPlaneProductsDataSourceModel{
		ID:                types.StringNull(),
		Domain:            domain,
		ProvisioningState: provisioningState,
		ProjectID:         projectID,
		Products:          types.ListNull(sharedPlaneProductObjectType),
	}
}

func TestSupercargoSharedPlaneProductsDataSource_MetadataAndSchema(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	d := NewSupercargoSharedPlaneProductsDataSource()
	var metaResp datasource.MetadataResponse
	d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "supercargo"}, &metaResp)
	assert.Equal(t, "supercargo_shared_plane_products", metaResp.TypeName)

	var schemaResp datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)

	attrs := schemaResp.Schema.Attributes
	require.Contains(t, attrs, "id")
	assert.True(t, attrs["id"].IsComputed())
	assert.False(t, attrs["id"].IsRequired())

	for _, optAttr := range []string{"domain", "provisioning_state", "project_id"} {
		require.Contains(t, attrs, optAttr)
		assert.True(t, attrs[optAttr].IsOptional(), "%s should be optional", optAttr)
	}

	productsAttr, ok := attrs["products"].(dschema.ListNestedAttribute)
	require.True(t, ok, "products must be ListNestedAttribute")
	assert.True(t, productsAttr.IsComputed())

	prodAttrs := productsAttr.NestedObject.Attributes
	for _, field := range []string{"urn", "slug", "domain", "owner_team", "provisioning_state", "push_invoker_sa", "raw_topic"} {
		require.Contains(t, prodAttrs, field)
		assert.True(t, prodAttrs[field].IsComputed(), "products.%s should be computed", field)
	}

	tablesAttr, ok := prodAttrs["internal_tables"].(dschema.ListNestedAttribute)
	require.True(t, ok, "products.internal_tables must be ListNestedAttribute")
	assert.True(t, tablesAttr.IsComputed())

	tableAttrs := tablesAttr.NestedObject.Attributes
	for _, field := range []string{"input_port_name", "contract_urn", "record_name", "dataset_id", "table_id", "bq_schema_json"} {
		require.Contains(t, tableAttrs, field)
		assert.True(t, tableAttrs[field].IsComputed(), "internal_tables.%s should be computed", field)
	}
}

func TestSupercargoSharedPlaneProductsDataSource_PlanPhaseAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("unknown provider during plan phase returns known empty products list", func(t *testing.T) {
		t.Parallel()
		d := &supercargoSharedPlaneProductsDataSource{
			client: &ProviderData{
				HubAddress: "unknown",
				HubClient:  nil,
			},
		}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(
			types.StringUnknown(),
			types.StringValue("READY"),
			types.StringUnknown(),
		)
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unknown provider plan phase must succeed: %v", resp.Diagnostics)

		var state supercargoSharedPlaneProductsDataSourceModel
		require.False(t, resp.State.Get(ctx, &state).HasError())
		assert.Equal(t, "shared-plane:unknown", state.ID.ValueString())
		assert.False(t, state.Products.IsNull(), "products must not be null")
		assert.False(t, state.Products.IsUnknown(), "products must not be unknown")

		var gotProducts []sharedPlaneProductModel
		require.False(t, state.Products.ElementsAs(ctx, &gotProducts, false).HasError())
		assert.Empty(t, gotProducts)
	})

	t.Run("nil provider data fails closed", func(t *testing.T) {
		t.Parallel()
		d := &supercargoSharedPlaneProductsDataSource{client: nil}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringNull())
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Provider Not Configured", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "hub_address")
	})

	t.Run("unconfigured HubClient with non-unknown address fails closed", func(t *testing.T) {
		t.Parallel()
		d := &supercargoSharedPlaneProductsDataSource{
			client: &ProviderData{
				HubAddress: "hub.example.internal:443",
				HubClient:  nil,
			},
		}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringNull())
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Provider Not Configured", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("invalid domain filter fails closed pre-RPC and redacts bearer token", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		var calls atomic.Int64
		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			calls.Add(1)
			return &hubv1.ListSharedPlaneProductsResponse{}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		secretToken := "secret" + "-jwt-domain-token"
		cfgModel := newSharedPlaneProductsTestConfigModel(
			types.StringValue("INVALID Bearer "+secretToken),
			types.StringNull(),
			types.StringNull(),
		)
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, int64(0), calls.Load(), "invalid domain must fail closed pre-RPC")
		assert.Equal(t, "Invalid Domain Filter", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Bearer [REDACTED]")
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), secretToken)
	})

	t.Run("invalid provisioning_state filter fails closed pre-RPC and redacts bearer token", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		var calls atomic.Int64
		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			calls.Add(1)
			return &hubv1.ListSharedPlaneProductsResponse{}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		secretToken := "secret" + "-jwt-state-token"
		cfgModel := newSharedPlaneProductsTestConfigModel(
			types.StringValue("payments"),
			types.StringValue("BOGUS Bearer "+secretToken),
			types.StringNull(),
		)
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, int64(0), calls.Load(), "invalid provisioning_state must fail closed pre-RPC")
		assert.Equal(t, "Invalid Provisioning State", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Bearer [REDACTED]")
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), secretToken)
	})

	t.Run("Unauthenticated gRPC error fails closed with Bearer [REDACTED]", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		secretToken := "eyJhbGciOiJSUzI1NiJ9." + "supersecretpayload"
		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			return nil, status.Errorf(codes.Unauthenticated, "Authorization: Bearer %s", secretToken)
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(
			types.StringValue("payments"),
			types.StringValue("READY"),
			types.StringValue("sc-prod-123"),
		)
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error Listing Shared-Plane Products", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Bearer [REDACTED]")
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), secretToken)
	})

	t.Run("single-page happy path via bufconn mock Hub", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			assert.Equal(t, "payments", req.GetDomain())
			assert.Equal(t, hubv1.ProvisioningState_PROVISIONING_STATE_READY, req.GetProvisioningState())
			return &hubv1.ListSharedPlaneProductsResponse{
				Products: []*hubv1.SharedPlaneProduct{
					{
						Domain:      "payments",
						ProductSlug: "card-auth",
						Manifest: &hubv1.ProductManifest{
							Meta: &hubv1.ProductMeta{
								Urn:   "urn:supercargo:hub:product:card-auth",
								Owner: &hubv1.Owner{TeamName: "payments-platform"},
							},
							Status: &hubv1.ProductStatus{
								ProvisioningState: hubv1.ProvisioningState_PROVISIONING_STATE_READY,
							},
						},
						InternalTables: []*hubv1.SharedPlaneTableSpec{
							{
								InputPortName: "raw_auth",
								ContractUrn:   "urn:supercargo:hub:contract:card-auth-event",
								RecordName:    "card_auth_event",
								DatasetId:     "card_auth_internal",
								TableId:       "card_auth_event",
								BqSchemaJson:  `[{"name":"event_id","type":"STRING","mode":"REQUIRED"}]`,
							},
						},
					},
				},
			}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(
			types.StringValue("payments"),
			types.StringValue("ready"),
			types.StringValue("sc-central-prod"),
		)
		req := datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel),
		}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected error: %v", resp.Diagnostics)

		var state supercargoSharedPlaneProductsDataSourceModel
		require.False(t, resp.State.Get(ctx, &state).HasError())
		assert.Equal(t, "shared-plane:payments:READY", state.ID.ValueString())

		var products []sharedPlaneProductModel
		require.False(t, state.Products.ElementsAs(ctx, &products, false).HasError())
		require.Len(t, products, 1)
		assert.Equal(t, "urn:supercargo:hub:product:card-auth", products[0].URN.ValueString())
		assert.Equal(t, "card-auth", products[0].Slug.ValueString())
		assert.Equal(t, "payments", products[0].Domain.ValueString())
		assert.Equal(t, "payments-platform", products[0].OwnerTeam.ValueString())
		assert.Equal(t, "PROVISIONING_STATE_READY", products[0].ProvisioningState.ValueString())
		assert.Equal(t, "sc-push-payments@sc-central-prod.iam.gserviceaccount.com", products[0].PushInvokerSA.ValueString())
		assert.Equal(t, "raw-shared-payments", products[0].RawTopic.ValueString())

		var tables []sharedPlaneTableModel
		require.False(t, products[0].InternalTables.ElementsAs(ctx, &tables, false).HasError())
		require.Len(t, tables, 1)
		assert.Equal(t, "raw_auth", tables[0].InputPortName.ValueString())
		assert.Equal(t, "urn:supercargo:hub:contract:card-auth-event", tables[0].ContractUrn.ValueString())
		assert.Equal(t, "card_auth_event", tables[0].RecordName.ValueString())
		assert.Equal(t, "card_auth_internal", tables[0].DatasetID.ValueString())
		assert.Equal(t, "card_auth_event", tables[0].TableID.ValueString())

		var parsed []map[string]any
		require.NoError(t, json.Unmarshal([]byte(tables[0].BQSchemaJSON.ValueString()), &parsed))
		require.Len(t, parsed, 1)
		assert.Equal(t, "event_id", parsed[0]["name"])
	})
}

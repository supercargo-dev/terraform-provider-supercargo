package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"github.com/supercargo-dev/core/pkg/validation"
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

func TestSupercargoSharedPlaneProductsDataSource_Configure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("nil provider data is no-op", func(t *testing.T) {
		t.Parallel()
		d := &supercargoSharedPlaneProductsDataSource{}
		var resp datasource.ConfigureResponse
		d.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.Nil(t, d.client)
	})

	t.Run("invalid provider data type fails closed", func(t *testing.T) {
		t.Parallel()
		d := &supercargoSharedPlaneProductsDataSource{}
		var resp datasource.ConfigureResponse
		d.Configure(ctx, datasource.ConfigureRequest{ProviderData: "bad-type"}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Unexpected Data Source Configure Data Type", resp.Diagnostics.Errors()[0].Summary())
		assert.Nil(t, d.client)
	})

	t.Run("valid provider data sets client", func(t *testing.T) {
		t.Parallel()
		_, providerData, _ := startMockHubServer(t)
		d := &supercargoSharedPlaneProductsDataSource{}
		var resp datasource.ConfigureResponse
		d.Configure(ctx, datasource.ConfigureRequest{ProviderData: providerData}, &resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.Equal(t, providerData, d.client)
	})
}

func TestSupercargoSharedPlaneProductsDataSource_PaginationSortingAndRedaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("multi-page pagination exhausts all pages", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		var callCount atomic.Int64
		var seenTokens []string

		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			callCount.Add(1)
			seenTokens = append(seenTokens, req.GetPageToken())
			switch req.GetPageToken() {
			case "":
				return &hubv1.ListSharedPlaneProductsResponse{
					Products: []*hubv1.SharedPlaneProduct{
						{
							Domain:      "zebra",
							ProductSlug: "zeta-events",
							Manifest: &hubv1.ProductManifest{
								Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:zeta-events"},
							},
						},
					},
					NextPageToken: "page-2",
				}, nil
			case "page-2":
				return &hubv1.ListSharedPlaneProductsResponse{
					Products: []*hubv1.SharedPlaneProduct{
						{
							Domain:      "alpha",
							ProductSlug: "beta-stream",
							Manifest: &hubv1.ProductManifest{
								Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:beta-stream"},
							},
						},
					},
					NextPageToken: "page-3",
				}, nil
			case "page-3":
				return &hubv1.ListSharedPlaneProductsResponse{
					Products: []*hubv1.SharedPlaneProduct{
						{
							Domain:      "alpha",
							ProductSlug: "alpha-stream",
							Manifest: &hubv1.ProductManifest{
								Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:alpha-stream"},
							},
						},
					},
					NextPageToken: "",
				}, nil
			default:
				return nil, fmt.Errorf("unexpected page token: %s", req.GetPageToken())
			}
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringValue("sc-central-prod"))
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected error: %v", resp.Diagnostics)
		assert.Equal(t, int64(3), callCount.Load())
		assert.Equal(t, []string{"", "page-2", "page-3"}, seenTokens)

		var state supercargoSharedPlaneProductsDataSourceModel
		require.False(t, resp.State.Get(ctx, &state).HasError())
		assert.Equal(t, "shared-plane:all", state.ID.ValueString())

		var products []sharedPlaneProductModel
		require.False(t, state.Products.ElementsAs(ctx, &products, false).HasError())
		require.Len(t, products, 3)
		assert.Equal(t, "alpha", products[0].Domain.ValueString())
		assert.Equal(t, "alpha-stream", products[0].Slug.ValueString())
		assert.Equal(t, "alpha", products[1].Domain.ValueString())
		assert.Equal(t, "beta-stream", products[1].Slug.ValueString())
		assert.Equal(t, "zebra", products[2].Domain.ValueString())
		assert.Equal(t, "zeta-events", products[2].Slug.ValueString())
	})

	t.Run("duplicate next_page_token cycle fails closed and redacts bearer token", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		secretToken := "secret" + "-cycle-jwt"
		var callCount atomic.Int64

		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			n := callCount.Add(1)
			if n == 1 {
				return &hubv1.ListSharedPlaneProductsResponse{
					NextPageToken: "Bearer " + secretToken,
				}, nil
			}
			return &hubv1.ListSharedPlaneProductsResponse{
				NextPageToken: "Bearer " + secretToken,
			}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringNull())
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, int64(2), callCount.Load())
		assert.Equal(t, "Error Listing Shared-Plane Products", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "cycle")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Bearer [REDACTED]")
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), secretToken)
	})

	t.Run("pagination max page cap fails closed", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		var callCount atomic.Int64

		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			n := callCount.Add(1)
			return &hubv1.ListSharedPlaneProductsResponse{
				NextPageToken: fmt.Sprintf("page-%d", n+1),
			}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringNull())
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, int64(maxPaginationPages), callCount.Load())
		assert.Equal(t, "Error Listing Shared-Plane Products", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "maximum pagination limit")
	})

	t.Run("deterministic sorting across products and internal_tables", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)

		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			return &hubv1.ListSharedPlaneProductsResponse{
				Products: []*hubv1.SharedPlaneProduct{
					{
						Domain:      "payments",
						ProductSlug: "ledger",
						Manifest:    &hubv1.ProductManifest{Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:ledger:v2"}},
					},
					{
						Domain:      "billing",
						ProductSlug: "invoices",
						Manifest:    &hubv1.ProductManifest{Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:invoices"}},
						InternalTables: []*hubv1.SharedPlaneTableSpec{
							{InputPortName: "port_b", ContractUrn: "urn:c:2", RecordName: "rec_b", TableId: "tbl_2"},
							{InputPortName: "port_a", ContractUrn: "urn:c:2", RecordName: "rec_a2", TableId: "tbl_b"},
							{InputPortName: "port_a", ContractUrn: "urn:c:2", RecordName: "rec_a1", TableId: "tbl_a"},
							{InputPortName: "port_a", ContractUrn: "urn:c:1", RecordName: "rec_a0", TableId: "tbl_z"},
						},
					},
					{
						Domain:      "payments",
						ProductSlug: "ledger",
						Manifest:    &hubv1.ProductManifest{Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:ledger:v1"}},
					},
				},
			}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringValue("sc-central"))
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError())

		var state supercargoSharedPlaneProductsDataSourceModel
		require.False(t, resp.State.Get(ctx, &state).HasError())

		var products []sharedPlaneProductModel
		require.False(t, state.Products.ElementsAs(ctx, &products, false).HasError())
		require.Len(t, products, 3)

		assert.Equal(t, "billing", products[0].Domain.ValueString())
		assert.Equal(t, "urn:supercargo:hub:product:ledger:v1", products[1].URN.ValueString())
		assert.Equal(t, "urn:supercargo:hub:product:ledger:v2", products[2].URN.ValueString())

		var tables []sharedPlaneTableModel
		require.False(t, products[0].InternalTables.ElementsAs(ctx, &tables, false).HasError())
		require.Len(t, tables, 4)
		assert.Equal(t, "tbl_z", tables[0].TableID.ValueString())
		assert.Equal(t, "tbl_a", tables[1].TableID.ValueString())
		assert.Equal(t, "tbl_b", tables[2].TableID.ValueString())
		assert.Equal(t, "tbl_2", tables[3].TableID.ValueString())
	})
}

func TestSupercargoSharedPlaneProductsDataSource_CanonicalTypeAndFallbackMatrix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("provisioning_state filter aliases and deterministic id", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name      string
			domain    types.String
			stateIn   types.String
			wantState hubv1.ProvisioningState
			wantID    string
		}{
			{
				name:      "empty filters",
				domain:    types.StringNull(),
				stateIn:   types.StringNull(),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED,
				wantID:    "shared-plane:all",
			},
			{
				name:      "short pending lowercase",
				domain:    types.StringNull(),
				stateIn:   types.StringValue("pending"),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_PENDING,
				wantID:    "shared-plane:all:PENDING",
			},
			{
				name:      "full provisioning proto name",
				domain:    types.StringValue("core-ledger"),
				stateIn:   types.StringValue("PROVISIONING_STATE_PROVISIONING"),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_PROVISIONING,
				wantID:    "shared-plane:core-ledger:PROVISIONING",
			},
			{
				name:      "short ready",
				domain:    types.StringValue("payments"),
				stateIn:   types.StringValue("READY"),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_READY,
				wantID:    "shared-plane:payments:READY",
			},
			{
				name:      "full failed proto name",
				domain:    types.StringNull(),
				stateIn:   types.StringValue("PROVISIONING_STATE_FAILED"),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_FAILED,
				wantID:    "shared-plane:all:FAILED",
			},
			{
				name:      "domain only",
				domain:    types.StringValue("payments"),
				stateIn:   types.StringValue(""),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED,
				wantID:    "shared-plane:payments:all",
			},
			{
				name:      "explicit unspecified state",
				domain:    types.StringNull(),
				stateIn:   types.StringValue("PROVISIONING_STATE_UNSPECIFIED"),
				wantState: hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED,
				wantID:    "shared-plane:all",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				mockSrv, providerData, _ := startMockHubServer(t)
				mockSrv.mu.Lock()
				mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
					assert.Equal(t, tc.wantState, req.GetProvisioningState())
					return &hubv1.ListSharedPlaneProductsResponse{}, nil
				}
				mockSrv.mu.Unlock()

				d := &supercargoSharedPlaneProductsDataSource{client: providerData}
				var schemaResp datasource.SchemaResponse
				d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

				cfgModel := newSharedPlaneProductsTestConfigModel(tc.domain, tc.stateIn, types.StringNull())
				req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
				var resp datasource.ReadResponse
				resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

				d.Read(ctx, req, &resp)
				require.False(t, resp.Diagnostics.HasError())

				var state supercargoSharedPlaneProductsDataSourceModel
				require.False(t, resp.State.Get(ctx, &state).HasError())
				assert.Equal(t, tc.wantID, state.ID.ValueString())
				var gotProducts []sharedPlaneProductModel
				require.False(t, state.Products.ElementsAs(ctx, &gotProducts, false).HasError())
				assert.Empty(t, gotProducts)
			})
		}
	})

	t.Run("fallbacks: hyphenated slug dataset, long domain SA hash, missing project_id, contract schema compilation", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		longDomain := "enterprise-payments-platform-eu"
		require.Greater(t, len(longDomain), 22)

		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			return &hubv1.ListSharedPlaneProductsResponse{
				Products: []*hubv1.SharedPlaneProduct{
					{
						// Omit top-level Domain & ProductSlug to verify fallback from manifest + URN
						Manifest: &hubv1.ProductManifest{
							Meta: &hubv1.ProductMeta{
								Urn:    "urn:supercargo:hub:product:card-auth-v2:v1",
								Domain: longDomain,
								Owner:  &hubv1.Owner{TeamName: "platform-core"},
							},
							InputPorts: []*hubv1.InputPort{
								{
									Name:        "card_events",
									ContractUrn: "urn:supercargo:hub:contract:card-events",
								},
							},
						},
						Contracts: []*hubv1.DataContract{
							{
								Meta: &hubv1.Meta{
									Urn: "urn:supercargo:hub:contract:card-events",
								},
								Schema: []*hubv1.Field{
									{Name: "event_id", Type: hubv1.DataType_DATA_TYPE_STRING, Mode: hubv1.FieldMode_FIELD_MODE_REQUIRED},
									{Name: "amount_cents", Type: hubv1.DataType_DATA_TYPE_INT64, Mode: hubv1.FieldMode_FIELD_MODE_REQUIRED},
									{Name: "is_refund", Type: hubv1.DataType_DATA_TYPE_BOOL, Mode: hubv1.FieldMode_FIELD_MODE_NULLABLE},
									{Name: "score", Type: hubv1.DataType_DATA_TYPE_FLOAT64, Mode: hubv1.FieldMode_FIELD_MODE_NULLABLE},
									{Name: "occurred_at", Type: hubv1.DataType_DATA_TYPE_TIMESTAMP, Mode: hubv1.FieldMode_FIELD_MODE_REQUIRED},
									{Name: "raw_bytes", Type: hubv1.DataType_DATA_TYPE_BYTES, Mode: hubv1.FieldMode_FIELD_MODE_NULLABLE},
									{Name: "tags", Type: hubv1.DataType_DATA_TYPE_STRING, Mode: hubv1.FieldMode_FIELD_MODE_REPEATED},
								},
							},
						},
						InternalTables: []*hubv1.SharedPlaneTableSpec{
							{
								InputPortName: "card_events",
								ContractUrn:   "urn:supercargo:hub:contract:card-events",
								RecordName:    "card_event_record",
								// Omit DatasetId, TableId, and BqSchemaJson to test fallbacks
							},
						},
					},
					{
						Domain:      "no-proj-domain",
						ProductSlug: "empty-tables",
						Manifest: &hubv1.ProductManifest{
							Meta: &hubv1.ProductMeta{
								Urn: "urn:supercargo:hub:product:empty-tables",
							},
						},
						InternalTables: []*hubv1.SharedPlaneTableSpec{},
					},
				},
			}, nil
		}
		mockSrv.mu.Unlock()

		// Read with project_id set
		d := &supercargoSharedPlaneProductsDataSource{client: providerData}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgWithProj := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringValue("sc-central-prod"))
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgWithProj)}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgWithProj)

		d.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected error: %v", resp.Diagnostics)

		var state supercargoSharedPlaneProductsDataSourceModel
		require.False(t, resp.State.Get(ctx, &state).HasError())

		var products []sharedPlaneProductModel
		require.False(t, state.Products.ElementsAs(ctx, &products, false).HasError())
		require.Len(t, products, 2)

		p0 := products[0]
		assert.Equal(t, longDomain, p0.Domain.ValueString())
		assert.Equal(t, "card-auth-v2", p0.Slug.ValueString())
		assert.Equal(t, "", p0.ProvisioningState.ValueString())
		assert.Equal(t, validation.SharedPushInvokerSAEmail(longDomain, "sc-central-prod"), p0.PushInvokerSA.ValueString())
		assert.Equal(t, "raw-shared-"+longDomain, p0.RawTopic.ValueString())

		// Verify SA ID part <= 30 chars
		saEmailParts := strings.Split(p0.PushInvokerSA.ValueString(), "@")
		require.Len(t, saEmailParts, 2)
		assert.LessOrEqual(t, len(saEmailParts[0]), 30)

		var tables []sharedPlaneTableModel
		require.False(t, p0.InternalTables.ElementsAs(ctx, &tables, false).HasError())
		require.Len(t, tables, 1)
		assert.Equal(t, "card_auth_v2_internal", tables[0].DatasetID.ValueString())
		assert.Equal(t, "card_event_record", tables[0].TableID.ValueString())

		var bqFields []map[string]any
		require.NoError(t, json.Unmarshal([]byte(tables[0].BQSchemaJSON.ValueString()), &bqFields))
		require.Len(t, bqFields, 7)

		p1 := products[1]
		assert.Equal(t, "no-proj-domain", p1.Domain.ValueString())
		var p1Tables []sharedPlaneTableModel
		require.False(t, p1.InternalTables.ElementsAs(ctx, &p1Tables, false).HasError())
		assert.Empty(t, p1Tables)

		// Now read with empty project_id to verify push_invoker_sa == ""
		cfgNoProj := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringNull())
		reqNoProj := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgNoProj)}
		var respNoProj datasource.ReadResponse
		respNoProj.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgNoProj)

		d.Read(ctx, reqNoProj, &respNoProj)
		require.False(t, respNoProj.Diagnostics.HasError())
		var stateNoProj supercargoSharedPlaneProductsDataSourceModel
		require.False(t, respNoProj.State.Get(ctx, &stateNoProj).HasError())
		var productsNoProj []sharedPlaneProductModel
		require.False(t, stateNoProj.Products.ElementsAs(ctx, &productsNoProj, false).HasError())
		require.Len(t, productsNoProj, 2)
		assert.Equal(t, "", productsNoProj[0].PushInvokerSA.ValueString())
	})

	t.Run("contract schema compilation failure fails closed with Bearer [REDACTED]", func(t *testing.T) {
		t.Parallel()
		mockSrv, providerData, _ := startMockHubServer(t)
		secretToken := "secret" + "-schema-compile-token"

		mockSrv.mu.Lock()
		mockSrv.ListSharedPlaneProductsHook = func(ctx context.Context, req *hubv1.ListSharedPlaneProductsRequest) (*hubv1.ListSharedPlaneProductsResponse, error) {
			return &hubv1.ListSharedPlaneProductsResponse{
				Products: []*hubv1.SharedPlaneProduct{
					{
						Domain:      "payments",
						ProductSlug: "bad-schema",
						Manifest:    &hubv1.ProductManifest{Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:bad-schema"}},
						Contracts: []*hubv1.DataContract{
							{
								Meta: &hubv1.Meta{Urn: "urn:supercargo:hub:contract:bad"},
								Schema: []*hubv1.Field{
									{Name: "Authorization: Bearer " + secretToken, Type: hubv1.DataType_DATA_TYPE_UNSPECIFIED},
								},
							},
						},
						InternalTables: []*hubv1.SharedPlaneTableSpec{
							{
								InputPortName: "raw",
								ContractUrn:   "urn:supercargo:hub:contract:bad",
								RecordName:    "bad_rec",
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

		cfgModel := newSharedPlaneProductsTestConfigModel(types.StringNull(), types.StringNull(), types.StringNull())
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		var resp datasource.ReadResponse
		resp.State = newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error Compiling Shared-Plane Product", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Bearer [REDACTED]")
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), secretToken)
	})

	t.Run("manifest output port project fallback and nil helper safety", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "", scrubSharedPlaneError(nil))

		prodWithPortProj := &hubv1.SharedPlaneProduct{
			Domain:      "finance",
			ProductSlug: "gl-ledger",
			Manifest: &hubv1.ProductManifest{
				Meta: &hubv1.ProductMeta{Urn: "urn:supercargo:hub:product:gl-ledger"},
				OutputPorts: []*hubv1.OutputPort{
					{
						Name: "main",
						Physical: &hubv1.PhysicalConfig{
							Bigquery: &hubv1.BigQueryConfig{Project: "finance-port-proj"},
						},
					},
				},
			},
			InternalTables: []*hubv1.SharedPlaneTableSpec{nil},
		}
		m, err := buildSharedPlaneProductModel(ctx, prodWithPortProj, "")
		require.NoError(t, err)
		assert.Equal(t, "sc-push-finance@finance-port-proj.iam.gserviceaccount.com", m.PushInvokerSA.ValueString())
		var tables []sharedPlaneTableModel
		require.False(t, m.InternalTables.ElementsAs(ctx, &tables, false).HasError())
		assert.Empty(t, tables)
	})
}

func TestAccSupercargoSharedPlaneProductsDataSource_Basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "supercargo" {
  hub_address = "localhost:50051"
}

data "supercargo_shared_plane_products" "this" {
  domain             = "payments"
  provisioning_state = "READY"
  project_id         = "sc-central-prod"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.supercargo_shared_plane_products.this", "id", "shared-plane:payments:READY"),
				),
			},
		},
	})
}

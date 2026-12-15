package provider

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"github.com/supercargo-dev/core/pkg/validation"
	"github.com/supercargo-dev/terraform-provider-supercargo/internal/hub"
	"github.com/supercargo-dev/terraform-provider-supercargo/internal/manifest"
)

const maxPaginationPages = 1000

var (
	_ datasource.DataSource              = &supercargoSharedPlaneProductsDataSource{}
	_ datasource.DataSourceWithConfigure = &supercargoSharedPlaneProductsDataSource{}
)

// NewSupercargoSharedPlaneProductsDataSource constructs the supercargo_shared_plane_products data source.
func NewSupercargoSharedPlaneProductsDataSource() datasource.DataSource {
	return &supercargoSharedPlaneProductsDataSource{}
}

type supercargoSharedPlaneProductsDataSource struct {
	client *ProviderData
}

type supercargoSharedPlaneProductsDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	Domain            types.String `tfsdk:"domain"`
	ProvisioningState types.String `tfsdk:"provisioning_state"`
	ProjectID         types.String `tfsdk:"project_id"`
	Products          types.List   `tfsdk:"products"`
}

type sharedPlaneProductModel struct {
	URN               types.String `tfsdk:"urn"`
	Slug              types.String `tfsdk:"slug"`
	Domain            types.String `tfsdk:"domain"`
	OwnerTeam         types.String `tfsdk:"owner_team"`
	ProvisioningState types.String `tfsdk:"provisioning_state"`
	PushInvokerSA     types.String `tfsdk:"push_invoker_sa"`
	RawTopic          types.String `tfsdk:"raw_topic"`
	InternalTables    types.List   `tfsdk:"internal_tables"`
}

type sharedPlaneTableModel struct {
	InputPortName types.String `tfsdk:"input_port_name"`
	ContractUrn   types.String `tfsdk:"contract_urn"`
	RecordName    types.String `tfsdk:"record_name"`
	DatasetID     types.String `tfsdk:"dataset_id"`
	TableID       types.String `tfsdk:"table_id"`
	BQSchemaJSON  types.String `tfsdk:"bq_schema_json"`
}

var sharedPlaneTableAttrTypes = map[string]attr.Type{
	"input_port_name": types.StringType,
	"contract_urn":    types.StringType,
	"record_name":     types.StringType,
	"dataset_id":      types.StringType,
	"table_id":        types.StringType,
	"bq_schema_json":  types.StringType,
}

var sharedPlaneTableObjectType = types.ObjectType{
	AttrTypes: sharedPlaneTableAttrTypes,
}

var sharedPlaneProductAttrTypes = map[string]attr.Type{
	"urn":                types.StringType,
	"slug":               types.StringType,
	"domain":             types.StringType,
	"owner_team":         types.StringType,
	"provisioning_state": types.StringType,
	"push_invoker_sa":    types.StringType,
	"raw_topic":          types.StringType,
	"internal_tables":    types.ListType{ElemType: sharedPlaneTableObjectType},
}

var sharedPlaneProductObjectType = types.ObjectType{
	AttrTypes: sharedPlaneProductAttrTypes,
}

func (d *supercargoSharedPlaneProductsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_plane_products"
}

func (d *supercargoSharedPlaneProductsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists shared-plane Data Products registered in Supercargo Hub for per-domain shared infrastructure provisioning.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Deterministic identifier for this shared-plane products query.",
				Computed:            true,
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "Optional business domain slug filter (^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$). Omit to query all shared-plane domains.",
				Optional:            true,
			},
			"provisioning_state": schema.StringAttribute{
				MarkdownDescription: "Optional provisioning state filter (PENDING, PROVISIONING, READY, FAILED, or full PROVISIONING_STATE_* proto name).",
				Optional:            true,
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "Optional central GCP project ID used to derive deterministic push_invoker_sa emails when omitted by product manifests.",
				Optional:            true,
			},
			"products": schema.ListNestedAttribute{
				MarkdownDescription: "Sorted list of shared-plane data products and their internal landing table specifications.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"urn": schema.StringAttribute{
							MarkdownDescription: "Globally unique Data Product URN.",
							Computed:            true,
						},
						"slug": schema.StringAttribute{
							MarkdownDescription: "Data Product slug identifier.",
							Computed:            true,
						},
						"domain": schema.StringAttribute{
							MarkdownDescription: "Resolved business domain slug for the Data Product.",
							Computed:            true,
						},
						"owner_team": schema.StringAttribute{
							MarkdownDescription: "Owning IDP team name.",
							Computed:            true,
						},
						"provisioning_state": schema.StringAttribute{
							MarkdownDescription: "Current Hub provisioning state string.",
							Computed:            true,
						},
						"push_invoker_sa": schema.StringAttribute{
							MarkdownDescription: "Deterministic GCP push invoker service account email for the domain.",
							Computed:            true,
						},
						"raw_topic": schema.StringAttribute{
							MarkdownDescription: "Canonical shared-plane raw Pub/Sub topic name (raw-shared-<domain>).",
							Computed:            true,
						},
						"internal_tables": schema.ListNestedAttribute{
							MarkdownDescription: "Sorted list of internal BigQuery landing table specifications for this product.",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"input_port_name": schema.StringAttribute{
										MarkdownDescription: "Input port name.",
										Computed:            true,
									},
									"contract_urn": schema.StringAttribute{
										MarkdownDescription: "Data Contract URN backing this landing table.",
										Computed:            true,
									},
									"record_name": schema.StringAttribute{
										MarkdownDescription: "Logical record name.",
										Computed:            true,
									},
									"dataset_id": schema.StringAttribute{
										MarkdownDescription: "Target BigQuery internal dataset ID (<slug_underscored>_internal).",
										Computed:            true,
									},
									"table_id": schema.StringAttribute{
										MarkdownDescription: "Target BigQuery internal table ID.",
										Computed:            true,
									},
									"bq_schema_json": schema.StringAttribute{
										MarkdownDescription: "BigQuery JSON schema definition for the landing table.",
										Computed:            true,
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *supercargoSharedPlaneProductsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*ProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Data Type",
			fmt.Sprintf("Expected *ProviderData, got: %T.", req.ProviderData),
		)
		return
	}

	d.client = data
}

func (d *supercargoSharedPlaneProductsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError(
			"Provider Not Configured",
			"The provider must be configured before reading shared-plane products. Hint: Configure provider \"supercargo\" with hub_address and valid OIDC credentials.",
		)
		return
	}

	var data supercargoSharedPlaneProductsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if d.client.HubClient == nil {
		if d.client.HubAddress == "unknown" {
			emptyProducts, listDiags := types.ListValueFrom(ctx, sharedPlaneProductObjectType, []sharedPlaneProductModel{})
			resp.Diagnostics.Append(listDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			data.ID = types.StringValue("shared-plane:unknown")
			data.Products = emptyProducts
			resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
			return
		}
		resp.Diagnostics.AddError(
			"Provider Not Configured",
			"The provider must be configured before reading shared-plane products. Hint: Configure provider \"supercargo\" with hub_address and valid OIDC credentials.",
		)
		return
	}

	domainFilter := ""
	if !data.Domain.IsNull() && !data.Domain.IsUnknown() {
		domainFilter = data.Domain.ValueString()
	}
	if domainFilter != "" {
		if err := validation.ValidateDomainSlug(domainFilter); err != nil {
			resp.Diagnostics.AddError(
				"Invalid Domain Filter",
				fmt.Sprintf("%s\n\nRemediation Hint: Set domain to a lowercase alphanumeric slug matching ^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$ (2-32 chars), or omit it to query all domains.", scrubSharedPlaneError(err)),
			)
			return
		}
	}

	rawStateFilter := ""
	if !data.ProvisioningState.IsNull() && !data.ProvisioningState.IsUnknown() {
		rawStateFilter = data.ProvisioningState.ValueString()
	}
	stateFilter, err := parseProvisioningStateFilter(rawStateFilter)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Provisioning State",
			fmt.Sprintf("%s\n\nRemediation Hint: Set provisioning_state to PENDING, PROVISIONING, READY, FAILED (or PROVISIONING_STATE_*), or omit it to query all states.", scrubSharedPlaneError(err)),
		)
		return
	}

	projectID := ""
	if !data.ProjectID.IsNull() && !data.ProjectID.IsUnknown() {
		projectID = strings.TrimSpace(data.ProjectID.ValueString())
	}

	var protoProducts []*hubv1.SharedPlaneProduct
	seenPageTokens := map[string]struct{}{"": {}}
	pageToken := ""

	for page := 0; ; page++ {
		if page >= maxPaginationPages {
			resp.Diagnostics.AddError(
				"Error Listing Shared-Plane Products",
				fmt.Sprintf("Could not list shared-plane products from Hub: exceeded maximum pagination limit of %d pages\n\nRemediation Hint: Narrow the domain or provisioning_state filter, or inspect Hub pagination cursor state.", maxPaginationPages),
			)
			return
		}

		hubResp, err := d.client.HubClient.ListSharedPlaneProducts(ctx, &hubv1.ListSharedPlaneProductsRequest{
			Domain:            domainFilter,
			ProvisioningState: stateFilter,
			PageToken:         pageToken,
		})
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Listing Shared-Plane Products",
				fmt.Sprintf("Could not list shared-plane products from Hub: %s\n\nRemediation Hint: Verify OIDC identity token, audience, or Hub reachability.", scrubSharedPlaneError(err)),
			)
			return
		}

		if hubResp != nil {
			protoProducts = append(protoProducts, hubResp.GetProducts()...)
		}

		nextToken := ""
		if hubResp != nil {
			nextToken = hubResp.GetNextPageToken()
		}
		if nextToken == "" {
			break
		}
		if _, seen := seenPageTokens[nextToken]; seen {
			resp.Diagnostics.AddError(
				"Error Listing Shared-Plane Products",
				fmt.Sprintf("Could not list shared-plane products from Hub: %s\n\nRemediation Hint: Verify OIDC identity token, audience, or Hub pagination cursor stability.", scrubSharedPlaneError(fmt.Errorf("pagination cycle detected: duplicate next_page_token %q", nextToken))),
			)
			return
		}
		seenPageTokens[nextToken] = struct{}{}
		pageToken = nextToken
	}

	productModels := make([]sharedPlaneProductModel, 0, len(protoProducts))
	for _, p := range protoProducts {
		if p == nil {
			continue
		}
		m, err := buildSharedPlaneProductModel(ctx, p, projectID)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Compiling Shared-Plane Product",
				scrubSharedPlaneError(err),
			)
			return
		}
		productModels = append(productModels, m)
	}
	sortSharedPlaneProducts(productModels)

	productsList, listDiags := types.ListValueFrom(ctx, sharedPlaneProductObjectType, productModels)
	resp.Diagnostics.Append(listDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(buildSharedPlaneDataSourceID(domainFilter, stateFilter))
	data.Products = productsList
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func buildSharedPlaneDataSourceID(domainFilter string, stateFilter hubv1.ProvisioningState) string {
	if domainFilter == "" && stateFilter == hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED {
		return "shared-plane:all"
	}
	domSeg := domainFilter
	if domSeg == "" {
		domSeg = "all"
	}
	stateSeg := "all"
	if stateFilter != hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED {
		stateSeg = strings.TrimPrefix(stateFilter.String(), "PROVISIONING_STATE_")
	}
	return fmt.Sprintf("shared-plane:%s:%s", domSeg, stateSeg)
}

func parseProvisioningStateFilter(raw string) (hubv1.ProvisioningState, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED, nil
	}
	upper := strings.ToUpper(trimmed)
	switch upper {
	case "UNSPECIFIED", "PROVISIONING_STATE_UNSPECIFIED":
		return hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED, nil
	case "PENDING", "PROVISIONING_STATE_PENDING":
		return hubv1.ProvisioningState_PROVISIONING_STATE_PENDING, nil
	case "PROVISIONING", "PROVISIONING_STATE_PROVISIONING":
		return hubv1.ProvisioningState_PROVISIONING_STATE_PROVISIONING, nil
	case "READY", "PROVISIONING_STATE_READY":
		return hubv1.ProvisioningState_PROVISIONING_STATE_READY, nil
	case "FAILED", "PROVISIONING_STATE_FAILED":
		return hubv1.ProvisioningState_PROVISIONING_STATE_FAILED, nil
	default:
		return hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED, fmt.Errorf("invalid provisioning_state %q", maskBearerTokens(trimmed))
	}
}

func scrubSharedPlaneError(err error) string {
	if err == nil {
		return ""
	}
	redacted := hub.RedactBearerToken(err)
	return maskBearerTokens(redacted.Error())
}

func buildSharedPlaneProductModel(ctx context.Context, p *hubv1.SharedPlaneProduct, defaultProjectID string) (sharedPlaneProductModel, error) {
	mf := p.GetManifest()
	urn := mf.GetMeta().GetUrn()

	slug := strings.TrimSpace(p.GetProductSlug())
	if slug == "" && urn != "" {
		slug = manifest.ExtractProductSlugFromURN(urn)
	}

	domain := strings.TrimSpace(p.GetDomain())
	if domain == "" {
		domain = validation.ResolveProductDomain(mf)
	}

	ownerTeam := strings.TrimSpace(mf.GetMeta().GetOwner().GetTeamName())

	provState := ""
	if st := mf.GetStatus().GetProvisioningState(); st != hubv1.ProvisioningState_PROVISIONING_STATE_UNSPECIFIED {
		provState = st.String()
	}

	resolvedProjectID := resolveSharedPlaneProjectID(mf, defaultProjectID)
	pushInvokerSA := validation.SharedPushInvokerSAEmail(domain, resolvedProjectID)
	rawTopic := validation.SharedRawTopicName(domain)

	contractsByURN := make(map[string]*hubv1.DataContract, len(p.GetContracts()))
	for _, c := range p.GetContracts() {
		if c != nil && c.GetMeta() != nil && c.GetMeta().GetUrn() != "" {
			if _, exists := contractsByURN[c.GetMeta().GetUrn()]; !exists {
				contractsByURN[c.GetMeta().GetUrn()] = c
			}
		}
	}

	inPortByName := make(map[string]*hubv1.InputPort, len(mf.GetInputPorts()))
	inPortByURN := make(map[string]*hubv1.InputPort, len(mf.GetInputPorts()))
	for _, ip := range mf.GetInputPorts() {
		if ip == nil {
			continue
		}
		if ip.GetName() != "" {
			inPortByName[ip.GetName()] = ip
		}
		inURN := ip.GetContractUrn()
		if ip.GetContract() != nil && ip.GetContract().GetUrn() != "" {
			inURN = ip.GetContract().GetUrn()
		}
		if inURN != "" {
			inPortByURN[inURN] = ip
		}
	}

	specs := p.GetInternalTables()
	tableModels := make([]sharedPlaneTableModel, 0, len(specs))
	for _, spec := range specs {
		if spec == nil {
			continue
		}
		datasetID := strings.TrimSpace(spec.GetDatasetId())
		if datasetID == "" && slug != "" {
			datasetID = strings.ReplaceAll(slug, "-", "_") + "_internal"
		}
		tableID := strings.TrimSpace(spec.GetTableId())
		if tableID == "" {
			tableID = strings.TrimSpace(spec.GetRecordName())
		}
		bqSchemaJSON := strings.TrimSpace(spec.GetBqSchemaJson())
		if bqSchemaJSON == "" {
			if contract, ok := contractsByURN[spec.GetContractUrn()]; ok {
				inPort := inPortByName[spec.GetInputPortName()]
				if inPort == nil {
					inPort = inPortByURN[spec.GetContractUrn()]
				}
				portOpts, err := manifest.ResolvePortSchemaOptions(mf, nil, inPort, contract.GetMeta().GetLabels(), contract.GetMeta().GetUrn(), manifest.SchemaOptions{})
				if err != nil {
					return sharedPlaneProductModel{}, fmt.Errorf("product %q contract %q: %w", urn, spec.GetContractUrn(), err)
				}
				compiled, err := manifest.ProtoFieldsToBigQueryJSON(contract.GetSchema(), portOpts)
				if err != nil {
					return sharedPlaneProductModel{}, fmt.Errorf("product %q contract %q: %w", urn, spec.GetContractUrn(), err)
				}
				bqSchemaJSON = compiled
			}
		}
		tableModels = append(tableModels, sharedPlaneTableModel{
			InputPortName: types.StringValue(spec.GetInputPortName()),
			ContractUrn:   types.StringValue(spec.GetContractUrn()),
			RecordName:    types.StringValue(spec.GetRecordName()),
			DatasetID:     types.StringValue(datasetID),
			TableID:       types.StringValue(tableID),
			BQSchemaJSON:  types.StringValue(bqSchemaJSON),
		})
	}
	sortSharedPlaneTables(tableModels)

	tablesList, diags := types.ListValueFrom(ctx, sharedPlaneTableObjectType, tableModels)
	if diags.HasError() {
		return sharedPlaneProductModel{}, fmt.Errorf("failed building internal_tables list for product %q: %s", urn, diags[0].Detail())
	}

	return sharedPlaneProductModel{
		URN:               types.StringValue(urn),
		Slug:              types.StringValue(slug),
		Domain:            types.StringValue(domain),
		OwnerTeam:         types.StringValue(ownerTeam),
		ProvisioningState: types.StringValue(provState),
		PushInvokerSA:     types.StringValue(pushInvokerSA),
		RawTopic:          types.StringValue(rawTopic),
		InternalTables:    tablesList,
	}, nil
}

func resolveSharedPlaneProjectID(mf *hubv1.ProductManifest, defaultProjectID string) string {
	if mf != nil {
		for _, op := range mf.GetOutputPorts() {
			if proj := strings.TrimSpace(op.GetPhysical().GetBigquery().GetProject()); proj != "" {
				return proj
			}
		}
	}
	return strings.TrimSpace(defaultProjectID)
}

func sortSharedPlaneProducts(products []sharedPlaneProductModel) {
	slices.SortFunc(products, func(a, b sharedPlaneProductModel) int {
		if c := cmp.Compare(a.Domain.ValueString(), b.Domain.ValueString()); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Slug.ValueString(), b.Slug.ValueString()); c != 0 {
			return c
		}
		return cmp.Compare(a.URN.ValueString(), b.URN.ValueString())
	})
}

func sortSharedPlaneTables(tables []sharedPlaneTableModel) {
	slices.SortFunc(tables, func(a, b sharedPlaneTableModel) int {
		if c := cmp.Compare(a.InputPortName.ValueString(), b.InputPortName.ValueString()); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ContractUrn.ValueString(), b.ContractUrn.ValueString()); c != 0 {
			return c
		}
		return cmp.Compare(a.TableID.ValueString(), b.TableID.ValueString())
	})
}

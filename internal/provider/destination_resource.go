package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/client"
)

var (
	_ resource.Resource                = &destinationResource{}
	_ resource.ResourceWithConfigure   = &destinationResource{}
	_ resource.ResourceWithImportState = &destinationResource{}
)

var filterAttributes = map[string]attr.Type{
	"field":  types.StringType,
	"values": types.SetType{ElemType: types.StringType},
}

type destinationResource struct {
	client *client.Client
}

type destinationModel struct {
	ID             types.String `tfsdk:"id"`
	SourceID       types.String `tfsdk:"source_id"`
	URL            types.String `tfsdk:"url"`
	RateLimit      types.Int64  `tfsdk:"rate_limit"`
	MaxConcurrency types.Int64  `tfsdk:"max_concurrency"`
	TimeoutMs      types.Int64  `tfsdk:"timeout_ms"`
	Retries        types.Int64  `tfsdk:"retries"`
	Filter         types.Object `tfsdk:"filter"`
	SigningSecret  types.String `tfsdk:"signing_secret"`
	CreatedAt      types.Int64  `tfsdk:"created_at"`
}

func NewDestinationResource() resource.Resource {
	return &destinationResource{}
}

func (r *destinationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_destination"
}

func (r *destinationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A destination: the URL Aceituno delivers the events of a source to. A source can have several.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Id of the destination.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"source_id": schema.StringAttribute{
				Required:      true,
				Description:   "Id of the source whose events are delivered. Changing it creates a new destination.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"url": schema.StringAttribute{
				Required:    true,
				Description: "HTTPS URL that receives the events.",
			},
			"rate_limit": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Deliveries per second, from 1 to 100. Keeps the current value when not set.",
				Validators:    []validator.Int64{int64validator.Between(1, 100)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"max_concurrency": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Deliveries in flight at the same time, from 1 to 50. Keeps the current value when not set.",
				Validators:    []validator.Int64{int64validator.Between(1, 50)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"timeout_ms": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Milliseconds to wait for an answer, from 1000 to 30000. Keeps the current value when not set.",
				Validators:    []validator.Int64{int64validator.Between(1000, 30000)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"retries": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Retries after a failed delivery, from 0 to 6. Keeps the current value when not set.",
				Validators:    []validator.Int64{int64validator.Between(0, 6)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"filter": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Only the events whose field has one of the values are delivered. Without a filter every event is.",
				Attributes: map[string]schema.Attribute{
					"field": schema.StringAttribute{
						Required:    true,
						Description: "What to look at: body:<path> for a field of the JSON body, with dots for nested fields (body:data.object.type), or header:<name> for a header, in lowercase (header:x-github-event).",
						Validators: []validator.String{
							stringvalidator.RegexMatches(regexp.MustCompile(`^(body:.+|header:.+)$`), "must start with body: or header:, like body:type or header:x-github-event"),
							stringvalidator.RegexMatches(regexp.MustCompile(`^(body:.+|header:[^A-Z]+)$`), "the header name must be in lowercase, like header:x-github-event"),
						},
					},
					"values": schema.SetAttribute{
						Required:    true,
						ElementType: types.StringType,
						Description: "Values of the field that let an event through. Without spaces around them.",
						Validators: []validator.Set{
							setvalidator.SizeAtLeast(1),
							setvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(`^\S(.*\S)?$`), "must not be empty or have spaces around it")),
						},
					},
				},
			},
			"signing_secret": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "Secret that signs each delivery, so the receiver can check it came from Aceituno.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.Int64Attribute{
				Computed:      true,
				Description:   "Unix time at which the destination was created.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *destinationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientOf(req.ProviderData, &resp.Diagnostics)
}

func (r *destinationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan destinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sourceID := plan.SourceID.ValueString()

	destination, err := r.client.CreateDestination(ctx, sourceID, inputOf(plan))
	if err != nil {
		resp.Diagnostics.AddError("Could not create the destination", err.Error())
		return
	}

	state := plan
	applyDestination(&state, destination)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)

	filter, diags := filterOf(ctx, plan.Filter)
	resp.Diagnostics.Append(diags...)
	if filter != nil {
		if err := r.client.SetFilter(ctx, sourceID, destination.ID, *filter); err != nil {
			resp.Diagnostics.AddError("Could not set the filter of the destination", err.Error())
		}
	}

	secret, err := r.client.GetSigningSecret(ctx, sourceID, destination.ID)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the signing secret of the destination", err.Error())
	}
	state.SigningSecret = types.StringValue(secret)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *destinationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state destinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sourceID, id := state.SourceID.ValueString(), state.ID.ValueString()

	destination, err := r.client.GetDestination(ctx, sourceID, id)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the destination", err.Error())
		return
	}
	applyDestination(&state, destination)

	filter, err := r.client.GetFilter(ctx, sourceID, id)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the filter of the destination", err.Error())
		return
	}
	state.Filter = objectOf(ctx, filter, &resp.Diagnostics)

	secret, err := r.client.GetSigningSecret(ctx, sourceID, id)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the signing secret of the destination", err.Error())
		return
	}
	state.SigningSecret = types.StringValue(secret)

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *destinationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior destinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sourceID, id := prior.SourceID.ValueString(), prior.ID.ValueString()

	destination, err := r.client.UpdateDestination(ctx, sourceID, id, inputOf(plan))
	if err != nil {
		resp.Diagnostics.AddError("Could not update the destination", err.Error())
		return
	}
	state := plan
	applyDestination(&state, destination)
	state.ID = prior.ID
	state.SigningSecret = prior.SigningSecret
	state.Filter = prior.Filter

	if !plan.Filter.Equal(prior.Filter) {
		filter, diags := filterOf(ctx, plan.Filter)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
		if filter == nil {
			err = r.client.DeleteFilter(ctx, sourceID, id)
		} else {
			err = r.client.SetFilter(ctx, sourceID, id, *filter)
		}
		if err != nil {
			resp.Diagnostics.AddError("Could not change the filter of the destination", err.Error())
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
		state.Filter = plan.Filter
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *destinationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state destinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDestination(ctx, state.SourceID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete the destination", err.Error())
	}
}

func (r *destinationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	sourceID, id, found := strings.Cut(req.ID, "/")
	if !found || sourceID == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import id", "Use the id in the form source_id/destination_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("source_id"), sourceID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

func applyDestination(model *destinationModel, destination *client.Destination) {
	model.ID = types.StringValue(destination.ID)
	model.URL = types.StringValue(destination.URL)
	model.RateLimit = types.Int64Value(destination.RateLimit)
	model.MaxConcurrency = types.Int64Value(destination.MaxConcurrency)
	model.TimeoutMs = types.Int64Value(destination.TimeoutMs)
	model.Retries = types.Int64Value(destination.Retries)
	model.CreatedAt = types.Int64Value(destination.CreatedAt)
}

func inputOf(model destinationModel) client.DestinationInput {
	return client.DestinationInput{
		URL:            model.URL.ValueString(),
		RateLimit:      known(model.RateLimit),
		MaxConcurrency: known(model.MaxConcurrency),
		TimeoutMs:      known(model.TimeoutMs),
		Retries:        known(model.Retries),
	}
}

func known(value types.Int64) *int64 {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	number := value.ValueInt64()
	return &number
}

func filterOf(ctx context.Context, object types.Object) (*client.Filter, diag.Diagnostics) {
	if object.IsNull() || object.IsUnknown() {
		return nil, nil
	}
	var fields struct {
		Field  types.String `tfsdk:"field"`
		Values types.Set    `tfsdk:"values"`
	}
	diags := object.As(ctx, &fields, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	var values []string
	diags.Append(fields.Values.ElementsAs(ctx, &values, false)...)
	return &client.Filter{Field: fields.Field.ValueString(), Values: values}, diags
}

func objectOf(ctx context.Context, filter *client.Filter, diags *diag.Diagnostics) types.Object {
	if filter == nil {
		return types.ObjectNull(filterAttributes)
	}
	values, valueDiags := types.SetValueFrom(ctx, types.StringType, filter.Values)
	diags.Append(valueDiags...)
	object, objectDiags := types.ObjectValue(filterAttributes, map[string]attr.Value{
		"field":  types.StringValue(filter.Field),
		"values": values,
	})
	diags.Append(objectDiags...)
	return object
}

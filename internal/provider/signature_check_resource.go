package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/client"
)

var (
	_ resource.Resource                = &signatureCheckResource{}
	_ resource.ResourceWithConfigure   = &signatureCheckResource{}
	_ resource.ResourceWithImportState = &signatureCheckResource{}
)

type signatureCheckResource struct {
	client *client.Client
}

type signatureCheckModel struct {
	ID           types.String `tfsdk:"id"`
	SourceID     types.String `tfsdk:"source_id"`
	ProviderName types.String `tfsdk:"provider_name"`
	Secret       types.String `tfsdk:"secret"`
}

func NewSignatureCheckResource() resource.Resource {
	return &signatureCheckResource{}
}

func (r *signatureCheckResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_signature_check"
}

func (r *signatureCheckResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Checks the signature the provider puts on each webhook of a source. Events with a wrong signature are refused.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Id of the source the check belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"source_id": schema.StringAttribute{
				Required:      true,
				Description:   "Id of the source to check. Changing it moves the check to another source.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"provider_name": schema.StringAttribute{
				Required:    true,
				Description: "Who signs the webhooks: stripe, github or shopify.",
				Validators:  []validator.String{stringvalidator.OneOf("stripe", "github", "shopify")},
			},
			"secret": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Signing secret the provider gave you, up to 256 characters. Aceituno never shows it again, so it is not read back.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 256)},
			},
		},
	}
}

func (r *signatureCheckResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientOf(req.ProviderData, &resp.Diagnostics)
}

func (r *signatureCheckResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan signatureCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.save(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *signatureCheckResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state signatureCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	provider, err := r.client.GetSignatureCheck(ctx, state.SourceID.ValueString())
	if client.IsNotFound(err) || (err == nil && provider == "") {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the signature check", err.Error())
		return
	}

	state.ProviderName = types.StringValue(provider)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *signatureCheckResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan signatureCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.save(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *signatureCheckResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state signatureCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteSignatureCheck(ctx, state.SourceID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not remove the signature check", err.Error())
	}
}

func (r *signatureCheckResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("source_id"), req.ID)...)
}

func (r *signatureCheckResource) save(ctx context.Context, model *signatureCheckModel, diags interface {
	AddError(string, string)
}) {
	err := r.client.SetSignatureCheck(ctx, model.SourceID.ValueString(), model.ProviderName.ValueString(), model.Secret.ValueString())
	if err != nil {
		diags.AddError("Could not set the signature check", err.Error())
		return
	}
	model.ID = model.SourceID
}

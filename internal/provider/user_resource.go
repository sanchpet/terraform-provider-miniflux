package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

var (
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
)

// NewUserResource is the resource factory registered with the provider.
func NewUserResource() resource.Resource { return &userResource{} }

type userResource struct{ baseResource }

type userModel struct {
	ID                types.Int64  `tfsdk:"id"`
	Username          types.String `tfsdk:"username"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	IsAdmin           types.Bool   `tfsdk:"is_admin"`
	OpenIDConnectID   types.String `tfsdk:"openid_connect_id"`
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A Miniflux account. The provider must authenticate as an administrator, and cannot delete the " +
			"account it authenticates as. **Deleting or replacing a user deletes its feeds, entries, read marks and " +
			"stars**; set `prevent_destroy` in its `lifecycle` block to guard against that. Feeds and categories belong " +
			"to the account the provider authenticates as, so those of this user need a second provider configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "User ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"username": schema.StringAttribute{
				Required:    true,
				Description: "Username, in lower case: Miniflux stores it so.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[^\p{Lu}]*$`), "must be in lower case"),
				},
			},
			"password_wo": schema.StringAttribute{
				Required:  true,
				WriteOnly: true,
				Description: "Password, at least 6 characters. Write-only: it is stored neither in the plan nor in the state, " +
					"which needs Terraform 1.11 or later. It is sent when the user is created and when " +
					"`password_wo_version` changes.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(6)},
			},
			"password_wo_version": schema.Int64Attribute{
				Optional:    true,
				Description: "Change it to send `password_wo` again, e.g. after a rotation.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"is_admin": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the user is an administrator. Defaults to `false`.",
			},
			"openid_connect_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Subject (`sub`) of the OpenID Connect account that signs in as this user. Miniflux accepts it " +
					"only when a user is created, so **changing it replaces the user**. Left out, the link is not managed.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
		},
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userModel
	var password types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &password)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.Username.ValueString()
	user, err := r.client.createUser(ctx, &miniflux.UserCreationRequest{
		Username:        name,
		Password:        password.ValueString(),
		IsAdmin:         plan.IsAdmin.ValueBool(),
		OpenIDConnectID: plan.OpenIDConnectID.ValueString(),
	})
	if err != nil {
		detail := err.Error()
		if existing, findErr := r.client.UserByUsernameContext(ctx, name); findErr == nil {
			detail += fmt.Sprintf("\n\nThe user already exists with ID %d. To manage it, import it by its username.", existing.ID)
		}
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to create user %q", name), detail)
		return
	}
	plan.apply(user)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user, err := r.client.UserByIDContext(ctx, state.ID.ValueInt64())
	if errors.Is(err, miniflux.ErrNotFound) {
		if err = r.confirmAPI(ctx); err == nil {
			resp.State.RemoveResource(ctx) // deleted outside Terraform
			return
		}
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to read user %d", state.ID.ValueInt64()), err.Error())
		return
	}
	if state.isAnother(user) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.apply(user)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userModel
	var password types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &password)...)
	if resp.Diagnostics.HasError() {
		return
	}
	changes := &miniflux.UserModificationRequest{
		Username: plan.Username.ValueStringPointer(),
		IsAdmin:  plan.IsAdmin.ValueBoolPointer(),
	}
	if !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) {
		changes.Password = password.ValueStringPointer()
	}
	user, err := r.client.UpdateUserContext(ctx, plan.ID.ValueInt64(), changes)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to update user %q", plan.Username.ValueString()), err.Error())
		return
	}
	plan.apply(user)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteUserContext(ctx, state.ID.ValueInt64())
	if errors.Is(err, miniflux.ErrNotFound) {
		err = r.confirmAPI(ctx)
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to delete user %q", state.Username.ValueString()), err.Error())
	}
}

// ImportState accepts a user ID or a username. A number is read as an ID.
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var user *miniflux.User
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err == nil {
		user, err = r.client.UserByIDContext(ctx, id)
	} else {
		user, err = r.client.UserByUsernameContext(ctx, req.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to read user %q", req.ID), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), user.ID)...)
}

// isAnother tells a user that took over the ID in an emptied database, where IDs
// start over, from a renamed one. A freshly imported state has no username yet.
func (m *userModel) isAnother(u *miniflux.User) bool {
	if m.Username.IsNull() || m.Username.ValueString() == u.Username {
		return false
	}
	return u.OpenIDConnectID == "" || m.OpenIDConnectID.ValueString() != u.OpenIDConnectID
}

func (m *userModel) apply(u *miniflux.User) {
	m.ID = types.Int64Value(u.ID)
	m.Username = types.StringValue(u.Username)
	m.IsAdmin = types.BoolValue(u.IsAdmin)
	m.OpenIDConnectID = types.StringValue(u.OpenIDConnectID)
}

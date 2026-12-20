package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

var (
	_ resource.ResourceWithConfigure   = (*categoryResource)(nil)
	_ resource.ResourceWithImportState = (*categoryResource)(nil)
)

// NewCategoryResource is the resource factory registered with the provider.
func NewCategoryResource() resource.Resource { return &categoryResource{} }

type categoryResource struct{ baseResource }

type categoryModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Title        types.String `tfsdk:"title"`
	HideGlobally types.Bool   `tfsdk:"hide_globally"`
}

func (r *categoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_category"
}

func (r *categoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A feed category. Miniflux deletes the feeds of a deleted category, so the provider refuses to " +
			"delete a category that still has feeds. To move its feeds and remove it in one apply, set " +
			"`create_before_destroy` in its `lifecycle` block beforehand; otherwise move them in one apply and " +
			"remove the category in the next. Every new user already has a category named `All`: import it " +
			"to manage it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "Category ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "Title, unique for the user regardless of letter case.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"hide_globally": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Hide the entries of this category in the global unread list. Defaults to `false`.",
			},
		},
	}
}

func (r *categoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan categoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	category, err := r.client.CreateCategoryWithOptionsContext(ctx, &miniflux.CategoryCreationRequest{
		Title:        plan.Title.ValueString(),
		HideGlobally: plan.HideGlobally.ValueBool(),
	})
	if err != nil {
		detail := err.Error()
		if existing, findErr := r.find(ctx, byTitle(plan.Title.ValueString())); findErr == nil && existing != nil {
			detail += fmt.Sprintf("\n\nThe category already exists with ID %d. To manage it, import it with the ID %d or its title.",
				existing.ID, existing.ID)
		}
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to create category %q", plan.Title.ValueString()), detail)
		return
	}
	plan.apply(category)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *categoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state categoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()
	category, err := r.find(ctx, func(c *miniflux.Category) bool { return c.ID == id })
	if err != nil {
		resp.Diagnostics.AddError("Failed to read categories", err.Error())
		return
	}
	if category == nil {
		resp.State.RemoveResource(ctx) // deleted outside Terraform
		return
	}
	state.apply(category)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *categoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan categoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	category, err := r.client.UpdateCategoryWithOptionsContext(ctx, plan.ID.ValueInt64(), &miniflux.CategoryModificationRequest{
		Title:        plan.Title.ValueStringPointer(),
		HideGlobally: plan.HideGlobally.ValueBoolPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to update category %q", plan.Title.ValueString()), err.Error())
		return
	}
	plan.apply(category)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *categoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state categoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, summary := state.ID.ValueInt64(), fmt.Sprintf("Failed to delete category %q", state.Title.ValueString())

	feeds, err := r.client.CategoryFeedsContext(ctx, id)
	if err == nil && len(feeds) > 0 {
		lines := make([]string, len(feeds))
		for i, feed := range feeds {
			lines[i] = fmt.Sprintf("  - %s (ID %d, %s)", feed.Title, feed.ID, feed.FeedURL)
		}
		resp.Diagnostics.AddError(summary, fmt.Sprintf(
			"Miniflux would delete these feeds and their entries together with the category:\n%s\n\n"+
				"Move or delete them first. Terraform deletes a removed category before it updates the feeds leaving it, so "+
				"keep the category in the configuration until they have moved, or set `create_before_destroy` on it beforehand.",
			strings.Join(lines, "\n")))
		return
	}
	if err == nil {
		err = r.client.DeleteCategoryContext(ctx, id)
	}
	if errors.Is(err, miniflux.ErrNotFound) {
		err = r.confirmAPI(ctx)
	}
	if err != nil {
		resp.Diagnostics.AddError(summary, err.Error())
	}
}

// ImportState accepts a category ID or a title. A title keeps `import` blocks
// valid for an instance rebuilt from scratch, where IDs differ.
func (r *categoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	category, err := r.find(ctx, func(c *miniflux.Category) bool { return strconv.FormatInt(c.ID, 10) == req.ID })
	if err == nil && category == nil {
		category, err = r.find(ctx, byTitle(req.ID))
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read categories", err.Error())
		return
	}
	if category == nil {
		resp.Diagnostics.AddError("Category not found", fmt.Sprintf("There is no category with the ID or title %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), category.ID)...)
}

// find returns the first category satisfying match, or nil. The API has no call
// for a single category.
func (r *categoryResource) find(ctx context.Context, match func(*miniflux.Category) bool) (*miniflux.Category, error) {
	categories, err := r.client.CategoriesContext(ctx)
	if err != nil {
		return nil, err
	}
	for _, category := range categories {
		if match(category) {
			return category, nil
		}
	}
	return nil, nil
}

func byTitle(title string) func(*miniflux.Category) bool {
	return func(c *miniflux.Category) bool { return strings.EqualFold(c.Title, title) }
}

func (m *categoryModel) apply(c *miniflux.Category) {
	m.ID = types.Int64Value(c.ID)
	m.Title = types.StringValue(c.Title)
	m.HideGlobally = types.BoolValue(c.HideGlobally)
}

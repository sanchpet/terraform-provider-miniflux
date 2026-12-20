package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

var (
	_ resource.ResourceWithConfigure   = (*userSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*userSettingsResource)(nil)
)

// NewUserSettingsResource is the resource factory registered with the provider.
func NewUserSettingsResource() resource.Resource { return &userSettingsResource{} }

// userSettingsResource manages the settings of the authenticated user. The user
// always exists, so Create adopts it and Delete only forgets it.
type userSettingsResource struct{ baseResource }

type userSettingsModel struct {
	ID                        types.Int64   `tfsdk:"id"`
	BlockFilterEntryRules     types.List    `tfsdk:"block_filter_entry_rules"`
	KeepFilterEntryRules      types.List    `tfsdk:"keep_filter_entry_rules"`
	Theme                     types.String  `tfsdk:"theme"`
	Language                  types.String  `tfsdk:"language"`
	Timezone                  types.String  `tfsdk:"timezone"`
	EntrySortingDirection     types.String  `tfsdk:"entry_sorting_direction"`
	EntrySortingOrder         types.String  `tfsdk:"entry_sorting_order"`
	CategoriesSortingOrder    types.String  `tfsdk:"categories_sorting_order"`
	DefaultHomePage           types.String  `tfsdk:"default_home_page"`
	DisplayMode               types.String  `tfsdk:"display_mode"`
	GestureNav                types.String  `tfsdk:"gesture_nav"`
	Stylesheet                types.String  `tfsdk:"stylesheet"`
	CustomJS                  types.String  `tfsdk:"custom_js"`
	ExternalFontHosts         types.String  `tfsdk:"external_font_hosts"`
	EntriesPerPage            types.Int64   `tfsdk:"entries_per_page"`
	DefaultReadingSpeed       types.Int64   `tfsdk:"default_reading_speed"`
	CJKReadingSpeed           types.Int64   `tfsdk:"cjk_reading_speed"`
	MediaPlaybackRate         types.Float64 `tfsdk:"media_playback_rate"`
	KeyboardShortcuts         types.Bool    `tfsdk:"keyboard_shortcuts"`
	ShowReadingTime           types.Bool    `tfsdk:"show_reading_time"`
	EntrySwipe                types.Bool    `tfsdk:"entry_swipe"`
	MarkReadOnView            types.Bool    `tfsdk:"mark_read_on_view"`
	AlwaysOpenExternalLinks   types.Bool    `tfsdk:"always_open_external_links"`
	OpenExternalLinksInNewTab types.Bool    `tfsdk:"open_external_links_in_new_tab"`
}

func (r *userSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_settings"
}

func (r *userSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	text := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{
			Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		}
	}
	number := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		}
	}
	rules := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{
			ElementType: types.StringType,
			Optional:    true, Computed: true, Description: desc,
			Validators:    entryRuleValidators(),
			PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		}
	}

	fontHosts := text("Space-separated hosts that custom CSS may load fonts from. The API cannot clear it.")
	fontHosts.Validators = []validator.String{stringvalidator.LengthAtLeast(1)}

	resp.Schema = schema.Schema{
		Description: "Settings of the user the provider authenticates as, including the filter rules applied to " +
			"every feed. Declare it at most once per user. Only the settings present in the configuration are " +
			"managed: one that is left out keeps its current value, and destroying the resource changes nothing " +
			"on the server.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "User ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"block_filter_entry_rules": rules("Entries of any feed matching any of these rules are dropped. One " +
				"`Field=regex` rule per item, e.g. `EntryTitle=(?i)sponsored`."),
			"keep_filter_entry_rules": rules("Only entries matching one of these rules are kept, for every feed. " +
				"Same format as `block_filter_entry_rules`."),
			"theme": text("Theme: `light_serif`, `light_sans_serif`, `dark_serif`, `dark_sans_serif`, " +
				"`system_serif` or `system_sans_serif`."),
			"language":                 text("Interface language, e.g. `en_US`."),
			"timezone":                 text("Time zone, e.g. `Europe/Berlin`."),
			"entry_sorting_direction":  text("`asc` (older entries first) or `desc`."),
			"entry_sorting_order":      text("`published_at` or `created_at`."),
			"categories_sorting_order": text("`alphabetical` or `unread_count`."),
			"default_home_page":        text("`unread`, `starred`, `history`, `feeds` or `categories`."),
			"display_mode":             text("Web app display mode: `fullscreen`, `standalone`, `minimal-ui` or `browser`."),
			"gesture_nav":              text("Gesture to move between entries: `none`, `tap` or `swipe`."),
			"stylesheet":               text("Custom CSS."),
			"custom_js":                text("Custom JavaScript."),
			"external_font_hosts":      fontHosts,
			"entries_per_page":         number("Entries per page."),
			"default_reading_speed":    number("Reading speed in words per minute."),
			"cjk_reading_speed":        number("Reading speed for Chinese, Japanese and Korean, in characters per minute."),
			"media_playback_rate": schema.Float64Attribute{
				Optional: true, Computed: true,
				Description:   "Default audio and video playback speed, from `0.25` to `4`.",
				PlanModifiers: []planmodifier.Float64{float64planmodifier.UseStateForUnknown()},
			},
			"keyboard_shortcuts":             flag("Enable keyboard shortcuts."),
			"show_reading_time":              flag("Show the estimated reading time."),
			"entry_swipe":                    flag("Enable swiping entries on touch screens."),
			"mark_read_on_view":              flag("Mark an entry as read when it is opened."),
			"always_open_external_links":     flag("Open the original page instead of the entry view."),
			"open_external_links_in_new_tab": flag("Open external links in a new tab."),
		},
	}
}

func (r *userSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var cfg userSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user, err := r.updateMe(ctx, cfg)
	if err != nil {
		resp.Diagnostics.AddError("Failed to apply user settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, userSettingsFrom(user, cfg))...)
}

func (r *userSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user, err := r.client.MeContext(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read user settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, userSettingsFrom(user, state))...)
}

func (r *userSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var cfg userSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user, err := r.updateMe(ctx, cfg)
	if err != nil {
		resp.Diagnostics.AddError("Failed to apply user settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, userSettingsFrom(user, cfg))...)
}

// Delete only forgets the resource: the user outlives it, and the API has no
// "reset to defaults".
func (r *userSettingsResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

// ImportState ignores the given ID: the resource is always the authenticated user.
func (r *userSettingsResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	user, err := r.client.MeContext(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read user settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), user.ID)...)
}

// updateMe sends only the configured settings; the API leaves null ones as they are.
func (r *userSettingsResource) updateMe(ctx context.Context, cfg userSettingsModel) (*miniflux.User, error) {
	me, err := r.client.MeContext(ctx)
	if err != nil {
		return nil, err
	}
	return r.client.UpdateUserContext(ctx, me.ID, cfg.modificationRequest())
}

func (cfg userSettingsModel) modificationRequest() *miniflux.UserModificationRequest {
	return &miniflux.UserModificationRequest{
		BlockFilterEntryRules:     rulesPointer(cfg.BlockFilterEntryRules),
		KeepFilterEntryRules:      rulesPointer(cfg.KeepFilterEntryRules),
		Theme:                     cfg.Theme.ValueStringPointer(),
		Language:                  cfg.Language.ValueStringPointer(),
		Timezone:                  cfg.Timezone.ValueStringPointer(),
		EntryDirection:            cfg.EntrySortingDirection.ValueStringPointer(),
		EntryOrder:                cfg.EntrySortingOrder.ValueStringPointer(),
		CategoriesSortingOrder:    cfg.CategoriesSortingOrder.ValueStringPointer(),
		DefaultHomePage:           cfg.DefaultHomePage.ValueStringPointer(),
		DisplayMode:               cfg.DisplayMode.ValueStringPointer(),
		GestureNav:                cfg.GestureNav.ValueStringPointer(),
		Stylesheet:                cfg.Stylesheet.ValueStringPointer(),
		CustomJS:                  cfg.CustomJS.ValueStringPointer(),
		ExternalFontHosts:         cfg.ExternalFontHosts.ValueStringPointer(),
		EntriesPerPage:            intPointer(cfg.EntriesPerPage),
		DefaultReadingSpeed:       intPointer(cfg.DefaultReadingSpeed),
		CJKReadingSpeed:           intPointer(cfg.CJKReadingSpeed),
		MediaPlaybackRate:         cfg.MediaPlaybackRate.ValueFloat64Pointer(),
		KeyboardShortcuts:         cfg.KeyboardShortcuts.ValueBoolPointer(),
		ShowReadingTime:           cfg.ShowReadingTime.ValueBoolPointer(),
		EntrySwipe:                cfg.EntrySwipe.ValueBoolPointer(),
		MarkReadOnView:            cfg.MarkReadOnView.ValueBoolPointer(),
		AlwaysOpenExternalLinks:   cfg.AlwaysOpenExternalLinks.ValueBoolPointer(),
		OpenExternalLinksInNewTab: cfg.OpenExternalLinksInNewTab.ValueBoolPointer(),
	}
}

func userSettingsFrom(u *miniflux.User, known userSettingsModel) *userSettingsModel {
	return &userSettingsModel{
		ID:                        types.Int64Value(u.ID),
		BlockFilterEntryRules:     rulesToList(u.BlockFilterEntryRules),
		KeepFilterEntryRules:      rulesToList(u.KeepFilterEntryRules),
		Theme:                     types.StringValue(u.Theme),
		Language:                  types.StringValue(u.Language),
		Timezone:                  types.StringValue(u.Timezone),
		EntrySortingDirection:     types.StringValue(u.EntryDirection),
		EntrySortingOrder:         types.StringValue(u.EntryOrder),
		CategoriesSortingOrder:    types.StringValue(u.CategoriesSortingOrder),
		DefaultHomePage:           types.StringValue(u.DefaultHomePage),
		DisplayMode:               types.StringValue(u.DisplayMode),
		GestureNav:                types.StringValue(u.GestureNav),
		Stylesheet:                textValue(known.Stylesheet, u.Stylesheet),
		CustomJS:                  textValue(known.CustomJS, u.CustomJS),
		ExternalFontHosts:         types.StringValue(u.ExternalFontHosts),
		EntriesPerPage:            types.Int64Value(int64(u.EntriesPerPage)),
		DefaultReadingSpeed:       types.Int64Value(int64(u.DefaultReadingSpeed)),
		CJKReadingSpeed:           types.Int64Value(int64(u.CJKReadingSpeed)),
		MediaPlaybackRate:         types.Float64Value(u.MediaPlaybackRate),
		KeyboardShortcuts:         types.BoolValue(u.KeyboardShortcuts),
		ShowReadingTime:           types.BoolValue(u.ShowReadingTime),
		EntrySwipe:                types.BoolValue(u.EntrySwipe),
		MarkReadOnView:            types.BoolValue(u.MarkReadOnView),
		AlwaysOpenExternalLinks:   types.BoolValue(u.AlwaysOpenExternalLinks),
		OpenExternalLinksInNewTab: types.BoolValue(u.OpenExternalLinksInNewTab),
	}
}

func rulesPointer(list types.List) *string {
	if list.IsNull() {
		return nil
	}
	rules := listToRules(list)
	return &rules
}

func intPointer(v types.Int64) *int {
	if v.IsNull() {
		return nil
	}
	n := int(v.ValueInt64())
	return &n
}

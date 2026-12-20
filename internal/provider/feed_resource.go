package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

var (
	_ resource.ResourceWithConfigure   = (*feedResource)(nil)
	_ resource.ResourceWithImportState = (*feedResource)(nil)
)

// NewFeedResource is the resource factory registered with the provider.
func NewFeedResource() resource.Resource { return &feedResource{} }

type feedResource struct{ baseResource }

type feedModel struct {
	ID                          types.Int64  `tfsdk:"id"`
	FeedURL                     types.String `tfsdk:"feed_url"`
	CategoryID                  types.Int64  `tfsdk:"category_id"`
	Title                       types.String `tfsdk:"title"`
	Crawler                     types.Bool   `tfsdk:"crawler"`
	Disabled                    types.Bool   `tfsdk:"disabled"`
	HideGlobally                types.Bool   `tfsdk:"hide_globally"`
	IgnoreEntryUpdates          types.Bool   `tfsdk:"ignore_entry_updates"`
	NoMediaPlayer               types.Bool   `tfsdk:"no_media_player"`
	ScraperRules                types.String `tfsdk:"scraper_rules"`
	RewriteRules                types.String `tfsdk:"rewrite_rules"`
	URLRewriteRules             types.String `tfsdk:"url_rewrite_rules"`
	BlocklistRules              types.String `tfsdk:"blocklist_rules"`
	KeeplistRules               types.String `tfsdk:"keeplist_rules"`
	BlockFilterEntryRules       types.List   `tfsdk:"block_filter_entry_rules"`
	KeepFilterEntryRules        types.List   `tfsdk:"keep_filter_entry_rules"`
	UserAgent                   types.String `tfsdk:"user_agent"`
	Cookie                      types.String `tfsdk:"cookie"`
	Username                    types.String `tfsdk:"username"`
	Password                    types.String `tfsdk:"password"`
	ProxyURL                    types.String `tfsdk:"proxy_url"`
	FetchViaProxy               types.Bool   `tfsdk:"fetch_via_proxy"`
	IgnoreHTTPCache             types.Bool   `tfsdk:"ignore_http_cache"`
	AllowSelfSignedCertificates types.Bool   `tfsdk:"allow_self_signed_certificates"`
	DisableHTTP2                types.Bool   `tfsdk:"disable_http2"`
}

func (r *feedResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed"
}

func (r *feedResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{
			Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: desc + " Defaults to `false`.",
		}
	}
	text := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional: true, Computed: true, Default: stringdefault.StaticString(""),
			Description: desc,
		}
	}
	secret := func(desc string) schema.StringAttribute {
		a := text(desc)
		a.Sensitive = true
		return a
	}
	rules := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{
			ElementType: types.StringType,
			Optional:    true, Computed: true,
			Default:     listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{})),
			Validators:  entryRuleValidators(),
			Description: desc,
		}
	}

	resp.Schema = schema.Schema{
		Description: "A feed subscription. The server downloads the feed while creating it, so a feed that is " +
			"unreachable or is not a valid feed fails to create; later changes do not download it. Options left " +
			"out of the configuration are reset to their defaults, except `title`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "Feed ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"feed_url": schema.StringAttribute{
				Required: true,
				Description: "URL of the feed itself, not of the website. Changing it keeps the feed and its entries; " +
					"the new URL is not checked until the next refresh.",
			},
			"category_id": schema.Int64Attribute{
				Required:    true,
				Description: "ID of the category the feed belongs to.",
			},
			"title": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Title. When not set, the one published by the feed at creation is kept.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},

			"crawler":              flag("Download the original page of each entry instead of using the content of the feed."),
			"disabled":             flag("Stop refreshing the feed."),
			"hide_globally":        flag("Hide the entries of this feed in the global unread list."),
			"ignore_entry_updates": flag("Keep stored entries unchanged when the feed updates them."),
			"no_media_player":      flag("Show enclosures as links, without the audio and video player."),

			"scraper_rules":     text("CSS selectors that pick the content when `crawler` is enabled."),
			"rewrite_rules":     text("Content rewrite rules, e.g. `add_image_title,remove(\".ads\")`."),
			"url_rewrite_rules": text("Entry URL rewrite rule, e.g. `rewrite(\"^http:(.*)$\"|\"https:$1\")`."),
			"blocklist_rules":   text("Regular expression: entries whose URL, title, author or tags match are dropped."),
			"keeplist_rules": text("Regular expression: only entries whose URL, title, author or tags match are kept. " +
				"Ignored when there are `keep_filter_entry_rules`, here or in the user settings."),
			"block_filter_entry_rules": rules("Entries matching any of these rules are dropped. One `Field=regex` rule per " +
				"item, e.g. `EntryTitle=(?i)sponsored`."),
			"keep_filter_entry_rules": rules("Only entries matching one of these rules are kept. Same format as " +
				"`block_filter_entry_rules`."),

			"user_agent":                     text("User agent sent to the feed instead of the server default."),
			"cookie":                         secret("Cookie header sent to the feed."),
			"username":                       text("Username for a feed behind HTTP basic authentication."),
			"password":                       secret("Password for a feed behind HTTP basic authentication."),
			"proxy_url":                      secret("Proxy used for this feed only."),
			"fetch_via_proxy":                flag("Use the proxy configured on the server."),
			"ignore_http_cache":              flag("Ignore the `ETag` and `Last-Modified` headers of the feed."),
			"allow_self_signed_certificates": flag("Accept self-signed or invalid TLS certificates."),
			"disable_http2":                  flag("Do not use HTTP/2 for this feed."),
		},
	}
}

func (r *feedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan feedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	url := plan.FeedURL.ValueString()
	summary := fmt.Sprintf("Failed to create feed %s", url)

	id, err := r.client.CreateFeedContext(ctx, plan.creationRequest())
	if err != nil {
		detail := err.Error()
		if existing, findErr := r.findByURL(ctx, url); findErr == nil && existing != nil {
			detail += fmt.Sprintf("\n\nThe feed already exists with ID %d. To manage it, import it with the ID %d or its URL.",
				existing.ID, existing.ID)
		} else if !errors.Is(err, miniflux.ErrBadRequest) {
			detail += "\n\nMiniflux downloads a feed to create it. If the feed is temporarily down, apply again later."
		}
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	// Recorded first, so that a failure below leaves a tainted feed, not a forgotten one.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

	feed, err := r.client.FeedContext(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError(summary, err.Error())
		return
	}
	// Creation accepts no title, and stores the URL the server was redirected to.
	titleDiffers := !plan.Title.IsUnknown() && feed.Title != plan.Title.ValueString()
	if titleDiffers || feed.FeedURL != url {
		changes := &miniflux.FeedModificationRequest{FeedURL: &url}
		if titleDiffers {
			changes.Title = plan.Title.ValueStringPointer()
		}
		if feed, err = r.client.UpdateFeedContext(ctx, id, changes); err != nil {
			resp.Diagnostics.AddError(summary, err.Error())
			return
		}
	}
	plan.apply(feed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state feedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	feed, err := r.client.FeedContext(ctx, state.ID.ValueInt64())
	if errors.Is(err, miniflux.ErrNotFound) {
		if err = r.confirmAPI(ctx); err == nil {
			resp.State.RemoveResource(ctx) // deleted outside Terraform
			return
		}
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to read feed %d", state.ID.ValueInt64()), err.Error())
		return
	}
	if state.isAnother(feed) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.apply(feed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *feedResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan feedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	feed, err := r.client.UpdateFeedContext(ctx, plan.ID.ValueInt64(), plan.modificationRequest())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to update feed %s", plan.FeedURL.ValueString()), err.Error())
		return
	}
	plan.apply(feed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state feedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteFeedContext(ctx, state.ID.ValueInt64())
	if errors.Is(err, miniflux.ErrNotFound) {
		err = r.confirmAPI(ctx)
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Failed to delete feed %s", state.FeedURL.ValueString()), err.Error())
	}
}

// ImportState accepts a feed ID or a feed URL.
func (r *feedResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		feed, findErr := r.findByURL(ctx, req.ID)
		if findErr != nil {
			resp.Diagnostics.AddError("Failed to read feeds", findErr.Error())
			return
		}
		if feed == nil {
			resp.Diagnostics.AddError("Feed not found", fmt.Sprintf("There is no feed with the URL %q.", req.ID))
			return
		}
		id = feed.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

func (r *feedResource) findByURL(ctx context.Context, url string) (*miniflux.Feed, error) {
	feeds, err := r.client.FeedsContext(ctx)
	if err != nil {
		return nil, err
	}
	for _, feed := range feeds {
		if feed.FeedURL == url {
			return feed, nil
		}
	}
	return nil, nil
}

func (m *feedModel) creationRequest() *miniflux.FeedCreationRequest {
	return &miniflux.FeedCreationRequest{
		FeedURL:                     m.FeedURL.ValueString(),
		CategoryID:                  m.CategoryID.ValueInt64(),
		Crawler:                     m.Crawler.ValueBool(),
		Disabled:                    m.Disabled.ValueBool(),
		HideGlobally:                m.HideGlobally.ValueBool(),
		IgnoreEntryUpdates:          m.IgnoreEntryUpdates.ValueBool(),
		NoMediaPlayer:               m.NoMediaPlayer.ValueBool(),
		ScraperRules:                m.ScraperRules.ValueString(),
		RewriteRules:                m.RewriteRules.ValueString(),
		UrlRewriteRules:             m.URLRewriteRules.ValueString(),
		BlocklistRules:              m.BlocklistRules.ValueString(),
		KeeplistRules:               m.KeeplistRules.ValueString(),
		BlockFilterEntryRules:       listToRules(m.BlockFilterEntryRules),
		KeepFilterEntryRules:        listToRules(m.KeepFilterEntryRules),
		UserAgent:                   m.UserAgent.ValueString(),
		Cookie:                      m.Cookie.ValueString(),
		Username:                    m.Username.ValueString(),
		Password:                    m.Password.ValueString(),
		ProxyURL:                    m.ProxyURL.ValueString(),
		FetchViaProxy:               m.FetchViaProxy.ValueBool(),
		IgnoreHTTPCache:             m.IgnoreHTTPCache.ValueBool(),
		AllowSelfSignedCertificates: m.AllowSelfSignedCertificates.ValueBool(),
		DisableHTTP2:                m.DisableHTTP2.ValueBool(),
	}
}

func (m *feedModel) modificationRequest() *miniflux.FeedModificationRequest {
	blockRules, keepRules := listToRules(m.BlockFilterEntryRules), listToRules(m.KeepFilterEntryRules)
	return &miniflux.FeedModificationRequest{
		FeedURL:                     m.FeedURL.ValueStringPointer(),
		CategoryID:                  m.CategoryID.ValueInt64Pointer(),
		Title:                       m.Title.ValueStringPointer(),
		Crawler:                     m.Crawler.ValueBoolPointer(),
		Disabled:                    m.Disabled.ValueBoolPointer(),
		HideGlobally:                m.HideGlobally.ValueBoolPointer(),
		IgnoreEntryUpdates:          m.IgnoreEntryUpdates.ValueBoolPointer(),
		NoMediaPlayer:               m.NoMediaPlayer.ValueBoolPointer(),
		ScraperRules:                m.ScraperRules.ValueStringPointer(),
		RewriteRules:                m.RewriteRules.ValueStringPointer(),
		UrlRewriteRules:             m.URLRewriteRules.ValueStringPointer(),
		BlocklistRules:              m.BlocklistRules.ValueStringPointer(),
		KeeplistRules:               m.KeeplistRules.ValueStringPointer(),
		BlockFilterEntryRules:       &blockRules,
		KeepFilterEntryRules:        &keepRules,
		UserAgent:                   m.UserAgent.ValueStringPointer(),
		Cookie:                      m.Cookie.ValueStringPointer(),
		Username:                    m.Username.ValueStringPointer(),
		Password:                    m.Password.ValueStringPointer(),
		ProxyURL:                    m.ProxyURL.ValueStringPointer(),
		FetchViaProxy:               m.FetchViaProxy.ValueBoolPointer(),
		IgnoreHTTPCache:             m.IgnoreHTTPCache.ValueBoolPointer(),
		AllowSelfSignedCertificates: m.AllowSelfSignedCertificates.ValueBoolPointer(),
		DisableHTTP2:                m.DisableHTTP2.ValueBoolPointer(),
	}
}

// isAnother tells a feed that took over the ID in an emptied database from the
// declared one: an edit rarely changes both the URL and the title, and treating
// such an edit as a new feed overwrites nothing. State is empty during import.
func (m *feedModel) isAnother(f *miniflux.Feed) bool {
	return !m.FeedURL.IsNull() && m.FeedURL.ValueString() != f.FeedURL && m.Title.ValueString() != f.Title
}

func (m *feedModel) apply(f *miniflux.Feed) {
	m.ID = types.Int64Value(f.ID)
	m.FeedURL = types.StringValue(f.FeedURL)
	if f.Category != nil {
		m.CategoryID = types.Int64Value(f.Category.ID)
	}
	m.Title = types.StringValue(f.Title)
	m.Crawler = types.BoolValue(f.Crawler)
	m.Disabled = types.BoolValue(f.Disabled)
	m.HideGlobally = types.BoolValue(f.HideGlobally)
	m.IgnoreEntryUpdates = types.BoolValue(f.IgnoreEntryUpdates)
	m.NoMediaPlayer = types.BoolValue(f.NoMediaPlayer)
	m.ScraperRules = textValue(m.ScraperRules, f.ScraperRules)
	m.RewriteRules = textValue(m.RewriteRules, f.RewriteRules)
	m.URLRewriteRules = textValue(m.URLRewriteRules, f.UrlRewriteRules)
	m.BlocklistRules = textValue(m.BlocklistRules, f.BlocklistRules)
	m.KeeplistRules = textValue(m.KeeplistRules, f.KeeplistRules)
	m.BlockFilterEntryRules = rulesToList(f.BlockFilterEntryRules)
	m.KeepFilterEntryRules = rulesToList(f.KeepFilterEntryRules)
	m.UserAgent = types.StringValue(f.UserAgent)
	m.Cookie = types.StringValue(f.Cookie)
	m.Username = types.StringValue(f.Username)
	m.Password = types.StringValue(f.Password)
	m.ProxyURL = types.StringValue(f.ProxyURL)
	m.FetchViaProxy = types.BoolValue(f.FetchViaProxy)
	m.IgnoreHTTPCache = types.BoolValue(f.IgnoreHTTPCache)
	m.AllowSelfSignedCertificates = types.BoolValue(f.AllowSelfSignedCertificates)
	m.DisableHTTP2 = types.BoolValue(f.DisableHTTP2)
}

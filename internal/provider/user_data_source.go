// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ datasource.DataSource              = &UserDataSource{}
	_ datasource.DataSourceWithConfigure = &UserDataSource{}
)

// UserDataSource reads the authenticated API key identity (/v1/auth/user).
type UserDataSource struct {
	client *client.Client
}

// UserDataSourceModel describes the data.keenable_user schema model.
type UserDataSourceModel struct {
	UserID      types.String `tfsdk:"user_id"`
	Email       types.String `tfsdk:"email"`
	DisplayName types.String `tfsdk:"display_name"`
	OrgID       types.String `tfsdk:"org_id"`
	OrgName     types.String `tfsdk:"org_name"`
}

// NewUserDataSource constructs a new keenable_user data source.
func NewUserDataSource() datasource.DataSource {
	return &UserDataSource{}
}

func (d *UserDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *UserDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the user and organization identity associated with the configured Keenable API key (`/v1/auth/user`). Requires an API key.",
		Attributes: map[string]schema.Attribute{
			"user_id": schema.StringAttribute{
				MarkdownDescription: "ID of the user who created the API key.",
				Computed:            true,
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "Email address of the user, or null when unavailable.",
				Computed:            true,
			},
			"display_name": schema.StringAttribute{
				MarkdownDescription: "Display name of the user, or null when unset.",
				Computed:            true,
			},
			"org_id": schema.StringAttribute{
				MarkdownDescription: "ID of the organization the API key belongs to.",
				Computed:            true,
			},
			"org_name": schema.StringAttribute{
				MarkdownDescription: "Name of the organization, or null when unavailable.",
				Computed:            true,
			},
		},
	}
}

func (d *UserDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.Client, got %T.", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *UserDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !requireAPIKey(&resp.Diagnostics, "data.keenable_user", d.client.Keyless()) {
		return
	}

	identity, err := d.client.SDK.Identity(ctx, nil)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Read Keenable API Key Identity", err)
		return
	}

	state := UserDataSourceModel{
		UserID:      types.StringValue(identity.UserID),
		Email:       stringPtrOrNull(identity.Email),
		DisplayName: stringPtrOrNull(identity.DisplayName),
		OrgID:       types.StringValue(identity.OrgID),
		OrgName:     stringPtrOrNull(identity.OrgName),
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

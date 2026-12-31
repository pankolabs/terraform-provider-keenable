// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pankolabs/terraform-provider-keenable/internal/client"
)

var (
	_ datasource.DataSource              = &BillingDataSource{}
	_ datasource.DataSourceWithConfigure = &BillingDataSource{}
)

// BillingDataSource reads Keenable SKU pricing and organization balance (/v1/billing).
type BillingDataSource struct {
	client *client.Client
}

// BillingPriceVariantModel maps a search SKU pricing variant.
type BillingPriceVariantModel struct {
	Snippets   types.Bool   `tfsdk:"snippets"`
	DataPolicy types.String `tfsdk:"data_policy"`
	UnitPrice  MoneyModel   `tfsdk:"unit_price"`
	Source     types.String `tfsdk:"source"`
}

// BillingPriceModel maps a single SKU price entry.
type BillingPriceModel struct {
	SKU           types.String               `tfsdk:"sku"`
	Unit          types.String               `tfsdk:"unit"`
	UnitPrice     MoneyModel                 `tfsdk:"unit_price"`
	ListUnitPrice *MoneyModel                `tfsdk:"list_unit_price"`
	Source        types.String               `tfsdk:"source"`
	Variants      []BillingPriceVariantModel `tfsdk:"variants"`
}

// BillingAccountModel maps the organization's available balance metadata.
type BillingAccountModel struct {
	AvailableBalance MoneyModel        `tfsdk:"available_balance"`
	BillingURL       types.String      `tfsdk:"billing_url"`
	AsOf             timetypes.RFC3339 `tfsdk:"as_of"`
}

// BillingDataSourceModel describes the data.keenable_billing schema model.
type BillingDataSourceModel struct {
	Prices  []BillingPriceModel  `tfsdk:"prices"`
	Account *BillingAccountModel `tfsdk:"account"`
}

// NewBillingDataSource constructs a new keenable_billing data source.
func NewBillingDataSource() datasource.DataSource {
	return &BillingDataSource{}
}

func (d *BillingDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_billing"
}

func (d *BillingDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads Keenable SKU pricing and, when an API key is configured, the organization's available balance (`/v1/billing`). Read-only and free.",
		Attributes: map[string]schema.Attribute{
			"prices": schema.ListNestedAttribute{
				MarkdownDescription: "SKU unit prices (public list prices when keyless, or organization contract/list prices when authenticated).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"sku":             schema.StringAttribute{MarkdownDescription: "Billed SKU identifier (e.g. `search.pro`, `fetch.live`).", Computed: true},
						"unit":            schema.StringAttribute{MarkdownDescription: "Billing unit (`search`, `result`, `page`, or `delivery`).", Computed: true},
						"unit_price":      moneyDataSourceSchema("Effective price per unit."),
						"list_unit_price": moneyDataSourceSchema("Public list price per unit (present only when authenticated)."),
						"source":          schema.StringAttribute{MarkdownDescription: "Price source (`list` or `contract`, present only when authenticated).", Computed: true},
						"variants": schema.ListNestedAttribute{
							MarkdownDescription: "Search SKU pricing variants by snippet and data retention policy (authenticated only).",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"snippets":    schema.BoolAttribute{MarkdownDescription: "Whether the variant includes snippets.", Computed: true},
									"data_policy": schema.StringAttribute{MarkdownDescription: "Data retention policy (`standard` or `zdr`).", Computed: true},
									"unit_price":  moneyDataSourceSchema("Unit price for this variant."),
									"source":      schema.StringAttribute{MarkdownDescription: "Price source (`list` or `contract`).", Computed: true},
								},
							},
						},
					},
				},
			},
			"account": schema.SingleNestedAttribute{
				MarkdownDescription: "Organization balance details. Null when the provider is running without an API key.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"available_balance": moneyDataSourceSchema("Estimated remaining spendable balance (unused free allowance plus prepaid credits)."),
					"billing_url":       schema.StringAttribute{MarkdownDescription: "Console URL to manage billing and add credits.", Computed: true},
					"as_of":             schema.StringAttribute{MarkdownDescription: "RFC 3339 timestamp when the balance was read.", CustomType: timetypes.RFC3339Type{}, Computed: true},
				},
			},
		},
	}
}

func (d *BillingDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BillingDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	billing, err := d.client.SDK.Billing(ctx, nil)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Unable to Read Keenable Billing", err)
		return
	}

	prices := make([]BillingPriceModel, 0, len(billing.Prices))
	for _, p := range billing.Prices {
		var listPrice *MoneyModel
		if p.ListUnitPrice != nil {
			lp := moneyFromAPI(*p.ListUnitPrice)
			listPrice = &lp
		}

		variants := make([]BillingPriceVariantModel, 0, len(p.Variants))
		for _, v := range p.Variants {
			variants = append(variants, BillingPriceVariantModel{
				Snippets:   types.BoolValue(v.Snippets),
				DataPolicy: types.StringValue(v.DataPolicy),
				UnitPrice:  moneyFromAPI(v.UnitPrice),
				Source:     types.StringValue(v.Source),
			})
		}

		prices = append(prices, BillingPriceModel{
			SKU:           types.StringValue(p.SKU),
			Unit:          types.StringValue(p.Unit),
			UnitPrice:     moneyFromAPI(p.UnitPrice),
			ListUnitPrice: listPrice,
			Source:        stringPtrOrNull(p.Source),
			Variants:      variants,
		})
	}

	var account *BillingAccountModel
	if billing.Account != nil {
		account = &BillingAccountModel{
			AvailableBalance: moneyFromAPI(billing.Account.Balance.Available),
			BillingURL:       types.StringValue(billing.Account.BillingURL),
			AsOf:             rfc3339FromString(billing.Account.AsOf, &resp.Diagnostics),
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	state := BillingDataSourceModel{
		Prices:  prices,
		Account: account,
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

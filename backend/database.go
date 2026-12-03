package main

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed schema.sql
var schemaSQL string

func migrateDatabase(ctx context.Context, db *sql.DB) error {
	for _, statement := range strings.Split(schemaSQL, ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("execute schema statement: %w", err)
		}
	}
	return nil
}

func seedProducts(ctx context.Context, db *sql.DB, products []Product) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, product := range products {
		_, err := tx.ExecContext(ctx, `INSERT INTO products
			(slug, name, category, platform, region, price, currency, cover, description)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name, category = EXCLUDED.category,
			platform = EXCLUDED.platform, region = EXCLUDED.region, price = EXCLUDED.price,
			currency = EXCLUDED.currency, cover = EXCLUDED.cover, description = EXCLUDED.description`,
			product.Slug, product.Name, product.Category, product.Platform, product.Region,
			product.Price, product.Currency, product.Cover, product.Description)
		if err != nil {
			return fmt.Errorf("seed product %q: %w", product.Slug, err)
		}
		for _, offer := range product.Offers {
			_, err := tx.ExecContext(ctx, `INSERT INTO offers
				(id, product_slug, seller, price, currency, region, delivery)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (id) DO UPDATE SET product_slug = EXCLUDED.product_slug, seller = EXCLUDED.seller,
				price = EXCLUDED.price, currency = EXCLUDED.currency, region = EXCLUDED.region, delivery = EXCLUDED.delivery`,
				offer.ID, product.Slug, offer.Seller, offer.Price, offer.Currency, offer.Region, offer.Delivery)
			if err != nil {
				return fmt.Errorf("seed offer %q: %w", offer.ID, err)
			}
		}
	}
	return tx.Commit()
}

func seedHomepage(ctx context.Context, db *sql.DB) error {
	blocks := []HomepageBlock{
		{ID: "hero", Kind: "hero", Position: 1, Eyebrow: "A universe of games", Title: "Your next favorite", AccentText: "is closer.", Description: "Explore the marketplace and discover your next adventure.", CTALabel: "Explore the store", CTAHref: "/store"},
		{ID: "categories", Kind: "categories", Position: 2, Title: "Popular categories"},
		{ID: "recommended", Kind: "products", Position: 3, Eyebrow: "Find your next favorite", Title: "Recommended for you", CTALabel: "See all", CTAHref: "/store"},
		{ID: "highlights", Kind: "highlights", Position: 4, Eyebrow: "The marketplace", Title: "Built for your next playthrough"},
	}
	categoryItems := []HomepageItem{
		{Title: "Games", Icon: "⌘", Href: "/store"},
		{Title: "Gaming eCards", Icon: "▤", Href: "/store"},
		{Title: "eGift Cards", Icon: "▣", Href: "/store"},
		{Title: "E-money", Icon: "＄", Href: "/store"},
		{Title: "Steam", Icon: "✦", Href: "/store"},
		{Title: "PlayStation", Icon: "✦", Href: "/store"},
		{Title: "Xbox", Icon: "✦", Href: "/store"},
		{Title: "Nintendo", Icon: "✦", Href: "/store"},
	}
	highlightItems := []HomepageItem{
		{Title: "Store & search", Description: "Browse a focused catalog and find the right game.", Href: "/store", Theme: "green"},
		{Title: "Compare offers", Description: "Compare sellers, platforms, regions, and prices.", Href: "/store", Theme: "pink"},
		{Title: "Easy checkout", Description: "Complete a demo purchase and view your sample order.", Href: "/store", Theme: "blue"},
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, block := range blocks {
		_, err := tx.ExecContext(ctx, `INSERT INTO homepage_blocks
			(id, kind, position, eyebrow, title, accent_text, description, cta_label, cta_href, theme)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (id) DO UPDATE SET kind = EXCLUDED.kind, position = EXCLUDED.position,
			eyebrow = EXCLUDED.eyebrow, title = EXCLUDED.title, accent_text = EXCLUDED.accent_text,
			description = EXCLUDED.description, cta_label = EXCLUDED.cta_label,
			cta_href = EXCLUDED.cta_href, theme = EXCLUDED.theme`,
			block.ID, block.Kind, block.Position, block.Eyebrow, block.Title, block.AccentText,
			block.Description, block.CTALabel, block.CTAHref, block.Theme)
		if err != nil {
			return fmt.Errorf("seed homepage block %q: %w", block.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM homepage_block_items WHERE block_id = $1`, block.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM homepage_block_products WHERE block_id = $1`, block.ID); err != nil {
			return err
		}
	}
	for index, item := range categoryItems {
		if _, err := tx.ExecContext(ctx, `INSERT INTO homepage_block_items (block_id, position, title, description, icon, href, theme)
			VALUES ('categories', $1, $2, $3, $4, $5, $6)`, index+1, item.Title, item.Description, item.Icon, item.Href, item.Theme); err != nil {
			return fmt.Errorf("seed homepage category %q: %w", item.Title, err)
		}
	}
	for index, item := range highlightItems {
		if _, err := tx.ExecContext(ctx, `INSERT INTO homepage_block_items (block_id, position, title, description, icon, href, theme)
			VALUES ('highlights', $1, $2, $3, $4, $5, $6)`, index+1, item.Title, item.Description, item.Icon, item.Href, item.Theme); err != nil {
			return fmt.Errorf("seed homepage highlight %q: %w", item.Title, err)
		}
	}
	for index, slug := range []string{"last-orbit", "neon-rally", "moss-and-moon"} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO homepage_block_products (block_id, position, product_slug)
			VALUES ('recommended', $1, $2)`, index+1, slug); err != nil {
			return fmt.Errorf("seed recommended product %q: %w", slug, err)
		}
	}
	return tx.Commit()
}

func loadHomepage(ctx context.Context, db *sql.DB) ([]HomepageBlock, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, kind, position, eyebrow, title, accent_text, description, cta_label, cta_href, theme
		FROM homepage_blocks ORDER BY position`)
	if err != nil {
		return nil, err
	}
	blocks := make([]HomepageBlock, 0)
	indexes := make(map[string]int)
	for rows.Next() {
		var block HomepageBlock
		if err := rows.Scan(&block.ID, &block.Kind, &block.Position, &block.Eyebrow, &block.Title,
			&block.AccentText, &block.Description, &block.CTALabel, &block.CTAHref, &block.Theme); err != nil {
			rows.Close()
			return nil, err
		}
		block.Items = []HomepageItem{}
		block.Products = []Product{}
		indexes[block.ID] = len(blocks)
		blocks = append(blocks, block)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	itemRows, err := db.QueryContext(ctx, `SELECT block_id, title, description, icon, href, theme
		FROM homepage_block_items ORDER BY block_id, position`)
	if err != nil {
		return nil, err
	}
	for itemRows.Next() {
		var blockID string
		var item HomepageItem
		if err := itemRows.Scan(&blockID, &item.Title, &item.Description, &item.Icon, &item.Href, &item.Theme); err != nil {
			itemRows.Close()
			return nil, err
		}
		if index, exists := indexes[blockID]; exists {
			blocks[index].Items = append(blocks[index].Items, item)
		}
	}
	if err := itemRows.Err(); err != nil {
		itemRows.Close()
		return nil, err
	}
	itemRows.Close()

	products, err := loadProducts(ctx, db)
	if err != nil {
		return nil, err
	}
	productBySlug := make(map[string]Product, len(products))
	for _, product := range products {
		productBySlug[product.Slug] = product
	}
	productRows, err := db.QueryContext(ctx, `SELECT block_id, product_slug FROM homepage_block_products ORDER BY block_id, position`)
	if err != nil {
		return nil, err
	}
	defer productRows.Close()
	for productRows.Next() {
		var blockID, slug string
		if err := productRows.Scan(&blockID, &slug); err != nil {
			return nil, err
		}
		if blockIndex, exists := indexes[blockID]; exists {
			if product, found := productBySlug[slug]; found {
				blocks[blockIndex].Products = append(blocks[blockIndex].Products, product)
			}
		}
	}
	if err := productRows.Err(); err != nil {
		return nil, err
	}
	return blocks, nil
}

func loadProducts(ctx context.Context, db *sql.DB) ([]Product, error) {
	rows, err := db.QueryContext(ctx, `SELECT slug, name, category, platform, region, price, currency, cover, description
		FROM products WHERE moderation_status = 'approved' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	products := make([]Product, 0)
	productIndexes := make(map[string]int)
	for rows.Next() {
		var product Product
		if err := rows.Scan(&product.Slug, &product.Name, &product.Category, &product.Platform, &product.Region,
			&product.Price, &product.Currency, &product.Cover, &product.Description); err != nil {
			rows.Close()
			return nil, err
		}
		product.Offers = []Offer{}
		productIndexes[product.Slug] = len(products)
		products = append(products, product)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	offerRows, err := db.QueryContext(ctx, `SELECT id, product_slug, seller, price, currency, region, delivery
		FROM offers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer offerRows.Close()
	for offerRows.Next() {
		var offer Offer
		var slug string
		if err := offerRows.Scan(&offer.ID, &slug, &offer.Seller, &offer.Price, &offer.Currency, &offer.Region, &offer.Delivery); err != nil {
			return nil, err
		}
		if index, exists := productIndexes[slug]; exists {
			if len(products[index].Offers) == 0 || offer.Price < products[index].Price {
				products[index].Price = offer.Price
				products[index].Currency = offer.Currency
			}
			products[index].Offers = append(products[index].Offers, offer)
		}
	}
	if err := offerRows.Err(); err != nil {
		return nil, err
	}
	return products, nil
}

func loadProduct(ctx context.Context, db *sql.DB, slug string) (Product, error) {
	var product Product
	err := db.QueryRowContext(ctx, `SELECT slug, name, category, platform, region, price, currency, cover, description
		FROM products WHERE slug = $1 AND moderation_status = 'approved'`, slug).Scan(&product.Slug, &product.Name, &product.Category,
		&product.Platform, &product.Region, &product.Price, &product.Currency, &product.Cover, &product.Description)
	if err != nil {
		return Product{}, err
	}
	product.Offers = []Offer{}
	rows, err := db.QueryContext(ctx, `SELECT id, seller, price, currency, region, delivery
		FROM offers WHERE product_slug = $1 ORDER BY price`, slug)
	if err != nil {
		return Product{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var offer Offer
		if err := rows.Scan(&offer.ID, &offer.Seller, &offer.Price, &offer.Currency, &offer.Region, &offer.Delivery); err != nil {
			return Product{}, err
		}
		product.Offers = append(product.Offers, offer)
	}
	if err := rows.Err(); err != nil {
		return Product{}, err
	}
	return product, nil
}

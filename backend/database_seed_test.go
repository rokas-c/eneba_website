package main

import (
	"context"
	"database/sql"
	"testing"
)

func initializeDemoContent(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	if err := seedProducts(ctx, db, sampleProducts); err != nil {
		t.Fatal(err)
	}
	if err := seedHomepage(ctx, db); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(query).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestDemoSeedingAddsFreshContentAndIsRepeatable(t *testing.T) {
	db := accountingTestDB(t)
	initializeDemoContent(t, db)

	var products, offers, blocks, items, blockProducts int
	if err := db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&products); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM offers`).Scan(&offers); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM homepage_blocks`).Scan(&blocks); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM homepage_block_items`).Scan(&items); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM homepage_block_products`).Scan(&blockProducts); err != nil {
		t.Fatal(err)
	}
	if products != len(sampleProducts) || offers != 12 || blocks != 4 || items != 11 || blockProducts != 3 {
		t.Fatalf("fresh database missing sample content: products=%d offers=%d blocks=%d items=%d recommended=%d", products, offers, blocks, items, blockProducts)
	}

	initializeDemoContent(t, db)
	var productsAfter, offersAfter, blocksAfter, itemsAfter, blockProductsAfter int
	for query, destination := range map[string]*int{
		`SELECT COUNT(*) FROM products`:                &productsAfter,
		`SELECT COUNT(*) FROM offers`:                  &offersAfter,
		`SELECT COUNT(*) FROM homepage_blocks`:         &blocksAfter,
		`SELECT COUNT(*) FROM homepage_block_items`:    &itemsAfter,
		`SELECT COUNT(*) FROM homepage_block_products`: &blockProductsAfter,
	} {
		if err := db.QueryRow(query).Scan(destination); err != nil {
			t.Fatal(err)
		}
	}
	if productsAfter != products || offersAfter != offers || blocksAfter != blocks || itemsAfter != items || blockProductsAfter != blockProducts {
		t.Fatalf("repeated seeding duplicated content: products=%d offers=%d blocks=%d items=%d recommended=%d", productsAfter, offersAfter, blocksAfter, itemsAfter, blockProductsAfter)
	}
}

func TestDemoSeedingPreservesExistingEditsAndUserContent(t *testing.T) {
	db := accountingTestDB(t)
	initializeDemoContent(t, db)

	if _, err := db.Exec(`UPDATE products SET name='Edited sample',price=42.25,image_url='/custom-art.svg' WHERE slug='last-orbit'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE offers SET seller='Edited sample seller',price=43.50 WHERE id='orbit-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE homepage_blocks SET title='Edited hero' WHERE id='hero'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE homepage_block_items SET title='Edited category' WHERE block_id='categories' AND position=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES('custom-product','Custom product','Games','PC','Global',9,'EUR','blue','user content')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO offers(id,product_slug,seller,price,currency,region,delivery) VALUES('custom-offer','custom-product','Custom seller',9,'EUR','Global','Instant')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO homepage_blocks(id,kind,position,title) VALUES('custom-block','highlights',99,'Custom block')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO homepage_block_items(block_id,position,title) VALUES('custom-block',99,'Custom homepage item')`); err != nil {
		t.Fatal(err)
	}

	initializeDemoContent(t, db)
	initializeDemoContent(t, db)

	var productName, imageURL, offerSeller, blockTitle, categoryTitle string
	var productPrice, offerPrice Money
	for query, target := range map[string]any{
		`SELECT name FROM products WHERE slug='last-orbit'`:                                 &productName,
		`SELECT image_url FROM products WHERE slug='last-orbit'`:                            &imageURL,
		`SELECT price FROM products WHERE slug='last-orbit'`:                                &productPrice,
		`SELECT seller FROM offers WHERE id='orbit-1'`:                                      &offerSeller,
		`SELECT price FROM offers WHERE id='orbit-1'`:                                       &offerPrice,
		`SELECT title FROM homepage_blocks WHERE id='hero'`:                                 &blockTitle,
		`SELECT title FROM homepage_block_items WHERE block_id='categories' AND position=1`: &categoryTitle,
	} {
		if err := db.QueryRow(query).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if productName != "Edited sample" || imageURL != "/custom-art.svg" || productPrice != 4225 || offerSeller != "Edited sample seller" || offerPrice != 4350 || blockTitle != "Edited hero" || categoryTitle != "Edited category" {
		t.Fatalf("seeding overwrote existing edits: product=%q image=%q productPrice=%v offer=%q offerPrice=%v hero=%q category=%q", productName, imageURL, productPrice, offerSeller, offerPrice, blockTitle, categoryTitle)
	}
	for _, query := range []string{
		`SELECT COUNT(*) FROM products WHERE slug='custom-product'`,
		`SELECT COUNT(*) FROM offers WHERE id='custom-offer'`,
		`SELECT COUNT(*) FROM homepage_blocks WHERE id='custom-block'`,
		`SELECT COUNT(*) FROM homepage_block_items WHERE block_id='custom-block' AND position=99 AND title='Custom homepage item'`,
	} {
		if countRows(t, db, query) != 1 {
			t.Fatalf("user-created content was not preserved: %s", query)
		}
	}
}

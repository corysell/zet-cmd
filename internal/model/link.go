package model

// Link represents a directional wikilink between two zettels.
type Link struct {
	From      string `db:"zettel_id"`
	To        string `db:"link_id"`
	CreatedAt Time   `db:"created_at"`
	UpdatedAt Time   `db:"updated_at"`
}

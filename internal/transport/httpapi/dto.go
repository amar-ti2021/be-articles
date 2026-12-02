package httpapi

import (
	"time"

	"article-be/internal/article"
)

type authorDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type articleDTO struct {
	ID        string    `json:"id"`
	Author    authorDTO `json:"author"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// toArticleDTO: time.Time berformat RFC 3339 dengan pecahan detik (mikrodetik), UTC.
func toArticleDTO(a article.Article) articleDTO {
	return articleDTO{
		ID:        a.ID.String(),
		Author:    authorDTO{ID: a.Author.ID.String(), Name: a.Author.Name},
		Title:     a.Title,
		Body:      a.Body,
		CreatedAt: a.CreatedAt.UTC(),
		UpdatedAt: a.UpdatedAt.UTC(),
	}
}

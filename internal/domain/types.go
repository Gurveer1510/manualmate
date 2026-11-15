package domain

import "time"

type Appliance struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Model          string    `json:"model"`
	Category       string    `json:"category"`
	Filename       string    `json:"filename"`
	Filepath       string    `json:"-"`
	Status         string    `json:"status"`
	Stage          string    `json:"stage"`
	Error          string    `json:"error"`
	Pages          int       `json:"pages"`
	Chunks         int       `json:"chunks"`
	Progress       int       `json:"progress"`
	EmbeddingModel string    `json:"embedding_model"`
	CreatedAt      time.Time `json:"created_at"`
}

type Chunk struct {
	ID     int64     `json:"id"`
	Page   int       `json:"page"`
	Text   string    `json:"text"`
	Vector []float64 `json:"-"`
	Score  float64   `json:"score"`
}

type Chat struct {
	ID          string    `json:"id"`
	ApplianceID string    `json:"appliance_id"`
	Title       string    `json:"title"`
	CreatedAt   time.Time `json:"created_at"`
}

type Message struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	Sources   []Chunk   `json:"sources"`
	Model     string    `json:"model"`
	CreatedAt time.Time `json:"created_at"`
}

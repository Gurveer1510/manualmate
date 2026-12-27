package config

import (
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr, DatabaseURL, UploadDir, Password, SessionSecret, Origin        string
	OllamaURL, EmbedModel, ChatModel, Provider, APIKey, APIURL, APIModel string
	SecureCookies                                                        bool
	EmbedProvider, CloudflareAccountID, CloudflareToken, ManualStorage   string
}

const CloudflareModel = "@cf/baai/bge-small-en-v1.5"

func Address() string {
	return env("ADDR", ":"+env("PORT", "8080"))
}

func Load() (Config, error) {
	c := Config{
		Addr: Address(), DatabaseURL: os.Getenv("DATABASE_URL"),
		UploadDir: env("UPLOAD_DIR", "./data/uploads"), Password: os.Getenv("APP_PASSWORD"),
		SessionSecret: os.Getenv("SESSION_SECRET"), Origin: strings.TrimRight(env("APP_ORIGIN", "http://localhost:8080"), "/"),
		OllamaURL:     strings.TrimRight(env("OLLAMA_URL", "http://localhost:11434"), "/"),
		EmbedProvider: env("EMBED_PROVIDER", "ollama"), ChatModel: env("CHAT_MODEL", "qwen2.5:0.5b-instruct-q4_K_M"),
		ManualStorage: env("MANUAL_STORAGE", "filesystem"),
		Provider:      env("LLM_PROVIDER", "ollama"), APIKey: os.Getenv("LLM_API_KEY"),
		APIModel: os.Getenv("LLM_API_MODEL"), APIURL: strings.TrimRight(os.Getenv("LLM_API_URL"), "/"),
	}
	switch c.EmbedProvider {
	case "ollama":
		c.EmbedModel = env("EMBED_MODEL", "all-minilm:22m")
	case "cloudflare":
		c.EmbedModel = CloudflareModel
		c.CloudflareAccountID = os.Getenv("CLOUDFLARE_ACCOUNT_ID")
		c.CloudflareToken = os.Getenv("CLOUDFLARE_API_TOKEN")
		if c.CloudflareAccountID == "" || c.CloudflareToken == "" {
			return c, errors.New("Cloudflare embeddings require CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_API_TOKEN")
		}
	default:
		return c, errors.New("EMBED_PROVIDER must be ollama or cloudflare")
	}
	if c.ManualStorage != "filesystem" && c.ManualStorage != "postgres" {
		return c, errors.New("MANUAL_STORAGE must be filesystem or postgres")
	}
	c.SecureCookies, _ = strconv.ParseBool(env("COOKIE_SECURE", "false"))
	if c.DatabaseURL == "" || len(c.Password) < 12 || len(c.SessionSecret) < 32 {
		return c, errors.New("DATABASE_URL, APP_PASSWORD (12+ characters), and SESSION_SECRET (32+ characters) are required")
	}
	if len(c.Password) > 72 {
		return c, errors.New("APP_PASSWORD must be at most 72 bytes")
	}
	if c.Provider != "ollama" && c.Provider != "groq" && c.Provider != "openrouter" {
		return c, errors.New("LLM_PROVIDER must be ollama, groq, or openrouter")
	}
	if c.Provider == "groq" {
		c.APIURL = "https://api.groq.com/openai/v1"
		if c.APIKey == "" {
			c.APIKey = os.Getenv("GROQ_API_KEY")
		}
		if c.APIModel == "" {
			c.APIModel = "qwen/qwen3.8-27b"
		}
	}
	if c.Provider == "openrouter" {
		c.APIURL = "https://openrouter.ai/api/v1"
		if !strings.HasSuffix(c.APIModel, ":free") {
			return c, errors.New("OpenRouter requires an explicit LLM_API_MODEL ending in :free; choose an available open-source model")
		}
	}
	if c.Provider != "ollama" && c.APIKey == "" {
		return c, errors.New("hosted chat requires LLM_API_KEY (or GROQ_API_KEY for Groq)")
	}
	u, err := url.Parse(c.Origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" {
		return c, errors.New("APP_ORIGIN must be an absolute http(s) origin without a path")
	}
	if u.Scheme == "https" {
		c.SecureCookies = true
	}
	return c, nil
}

func env(key, fallback string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return fallback
}

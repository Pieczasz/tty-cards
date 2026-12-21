package db

import (
	"gorm.io/gorm"
)

type Game struct {
	gorm.Model
	Slug string
	Name string
}

type GameRef struct {
	Slug string
	Name string
}

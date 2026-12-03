package model

type NoteSort string

const (
	SortNewest       NoteSort = "-created_at"
	SortOldest       NoteSort = "created_at"
	SortRecentUpdate NoteSort = "-updated_at"
	SortOldestUpdate NoteSort = "updated_at"
	SortTitleAsc     NoteSort = "title"
	SortTitleDesc    NoteSort = "-title"
)

var NoteSorts = []NoteSort{SortNewest, SortOldest, SortRecentUpdate, SortOldestUpdate, SortTitleAsc, SortTitleDesc}

type NoteQuery struct {
	Search string
	Sort   NoteSort
}

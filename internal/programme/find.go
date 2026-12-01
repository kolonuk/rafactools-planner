package programme

import (
	"database/sql"
	"errors"
)

// FindProgramme returns the id of a squadron's programme for a month.
func (s *Store) FindProgramme(squadronID int64, year, month int) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM programmes WHERE squadron_id = ? AND year = ? AND month = ?`, squadronID, year, month).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

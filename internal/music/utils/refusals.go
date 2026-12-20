package utils

// Refusal is a Tool call turned down: Claude reads its Message, and nothing changes.
type Refusal struct {
	Message string
}

func (r Refusal) Error() string { return r.Message }

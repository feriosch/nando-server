package utils

// Refusal is a Tool call that is turned down and changes nothing. The Connector's model reads its Message.
type Refusal struct {
	Message string
}

func (r Refusal) Error() string { return r.Message }

// Invalid is a Refusal of something sent wrong.
func Invalid(message string) error {
	return Refusal{Message: message}
}

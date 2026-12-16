package strategy

// Definition is a strategy as the registry holds it: how to build it, and
// which params a form must ask for.
type Definition struct {
	Factory Factory
	Fields  []Field // in the order a form shows them
}

// Field describes one param of a strategy, so the UI can ask for it without
// knowing the strategy. Checks on the values stay in the strategy's Factory.
type Field struct {
	Name    string    `json:"name"`  // key in the params JSON
	Label   string    `json:"label"` // shown in the form
	Type    FieldType `json:"type"`
	Options []Option  `json:"options,omitempty"` // choices of a Select
	Default any       `json:"default"`
}

// FieldType is the kind of input a Field needs.
type FieldType string

// Inputs a form can show.
const (
	Number FieldType = "number" // a whole number
	Select FieldType = "select" // one of Field.Options
)

// Option is one choice of a Select field.
type Option struct {
	Value any    `json:"value"` // goes into the params JSON
	Label string `json:"label"` // shown in the form
}

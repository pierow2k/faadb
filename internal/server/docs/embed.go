// Package docs registers the embedded Swagger specification.
package docs

import (
	_ "embed"

	"github.com/swaggo/swag"
)

//go:embed swagger.json
var swaggerJSON string

type swaggerDocument string

func (doc swaggerDocument) ReadDoc() string {
	return string(doc)
}

func init() {
	swag.Register(swag.Name, swaggerDocument(swaggerJSON))
}

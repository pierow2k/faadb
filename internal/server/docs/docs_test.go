package docs_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	_ "github.com/pierow2k/faadb/internal/server/docs" // Registers the embedded Swagger specification.
	"github.com/swaggo/swag"
)

func TestRegisteredSwaggerMatchesStaticContract(t *testing.T) {
	t.Parallel()

	registered, err := swag.ReadDoc()
	if err != nil {
		t.Fatalf("read registered Swagger document: %v", err)
	}

	static, err := os.ReadFile("swagger.json")
	if err != nil {
		t.Fatal(err)
	}

	var servedDocument, staticDocument map[string]any

	if err := json.Unmarshal([]byte(registered), &servedDocument); err != nil {
		t.Fatalf("decode registered Swagger document: %v", err)
	}

	if err := json.Unmarshal(static, &staticDocument); err != nil {
		t.Fatalf("decode checked-in Swagger document: %v", err)
	}

	// The rendering template emits an empty schemes list when the static
	// spec omits it. Both forms use the scheme of the request.
	if schemes, ok := servedDocument["schemes"].([]any); ok && len(schemes) == 0 {
		delete(servedDocument, "schemes")
	}

	if !reflect.DeepEqual(servedDocument, staticDocument) {
		t.Error("registered Swagger document differs from checked-in swagger.json")
	}
}

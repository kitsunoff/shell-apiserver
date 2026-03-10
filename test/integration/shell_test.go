package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"k8s.io/sample-apiserver/pkg/provider"
	shellregistry "k8s.io/sample-apiserver/pkg/registry/shell"
)

const testSchema = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: files.test.io
spec:
  group: test.io
  names:
    kind: File
    plural: files
    singular: file
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                content:
                  type: string
`

func setupFileProvider(t *testing.T) (*provider.Provider, string) {
	t.Helper()

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	os.MkdirAll(dataDir, 0755)

	// Write schema
	if err := os.WriteFile(filepath.Join(dir, "schema.yaml"), []byte(testSchema), 0644); err != nil {
		t.Fatal(err)
	}

	// Create read.sh - reads file content
	readScript := `#!/bin/sh
NAME="$1"
DATA_DIR="$(dirname "$0")/data"
FILE="${DATA_DIR}/${NAME}.json"

if [ ! -f "$FILE" ]; then
  exit 2
fi

cat "$FILE"
`
	if err := os.WriteFile(filepath.Join(dir, "read.sh"), []byte(readScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create list.sh - lists all files
	listScript := `#!/bin/sh
DATA_DIR="$(dirname "$0")/data"

echo '{"apiVersion":"test.io/v1","kind":"FileList","items":['
first=true
for f in "${DATA_DIR}"/*.json; do
  [ -f "$f" ] || continue
  if [ "$first" = true ]; then
    first=false
  else
    echo ","
  fi
  cat "$f"
done
echo ']}'
`
	if err := os.WriteFile(filepath.Join(dir, "list.sh"), []byte(listScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create create.sh - creates file
	createScript := `#!/bin/sh
DATA_DIR="$(dirname "$0")/data"
INPUT=$(cat)
NAME=$(echo "$INPUT" | jq -r '.metadata.name')

if [ -z "$NAME" ] || [ "$NAME" = "null" ]; then
  echo "metadata.name is required" >&2
  exit 4
fi

FILE="${DATA_DIR}/${NAME}.json"
if [ -f "$FILE" ]; then
  echo "File already exists" >&2
  exit 3
fi

echo "$INPUT" > "$FILE"
cat "$FILE"
`
	if err := os.WriteFile(filepath.Join(dir, "create.sh"), []byte(createScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create update.sh - updates file
	updateScript := `#!/bin/sh
NAME="$1"
DATA_DIR="$(dirname "$0")/data"
FILE="${DATA_DIR}/${NAME}.json"

if [ ! -f "$FILE" ]; then
  exit 2
fi

cat > "$FILE"
cat "$FILE"
`
	if err := os.WriteFile(filepath.Join(dir, "update.sh"), []byte(updateScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create delete.sh - deletes file
	deleteScript := `#!/bin/sh
NAME="$1"
DATA_DIR="$(dirname "$0")/data"
FILE="${DATA_DIR}/${NAME}.json"

if [ ! -f "$FILE" ]; then
  exit 2
fi

rm "$FILE"
`
	if err := os.WriteFile(filepath.Join(dir, "delete.sh"), []byte(deleteScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create watch.sh - watches for changes
	watchScript := `#!/bin/sh
DATA_DIR="$(dirname "$0")/data"

# Emit existing files
for f in "${DATA_DIR}"/*.json; do
  [ -f "$f" ] || continue
  echo "{\"type\": \"ADDED\", \"object\": $(cat "$f")}"
done

# Simple polling watch (for testing)
while true; do
  sleep 1
done
`
	if err := os.WriteFile(filepath.Join(dir, "watch.sh"), []byte(watchScript), 0755); err != nil {
		t.Fatal(err)
	}

	loader := provider.NewLoader(filepath.Dir(dir))
	p, err := loader.Load(filepath.Base(dir))
	if err != nil {
		t.Fatalf("failed to load provider: %v", err)
	}

	return p, dataDir
}

func TestIntegration_CRUD(t *testing.T) {
	p, _ := setupFileProvider(t)
	rest := shellregistry.NewREST(p)

	ctx := context.Background()

	// Create
	t.Run("Create", func(t *testing.T) {
		input := &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "test.io/v1",
				"kind":       "File",
				"metadata": map[string]interface{}{
					"name":      "test-file",
					"namespace": "default",
				},
				"spec": map[string]interface{}{
					"content": "hello world",
				},
			},
		}

		obj, err := rest.Create(ctx, input, nil, &metav1.CreateOptions{})
		if err != nil {
			t.Fatalf("Create failed: %v", err)
		}

		u := obj.(*unstructured.Unstructured)
		if u.GetName() != "test-file" {
			t.Errorf("expected name test-file, got %s", u.GetName())
		}
	})

	// Get
	t.Run("Get", func(t *testing.T) {
		obj, err := rest.Get(ctx, "test-file", &metav1.GetOptions{})
		if err != nil {
			t.Fatalf("Get failed: %v", err)
		}

		u := obj.(*unstructured.Unstructured)
		spec, _, _ := unstructured.NestedMap(u.Object, "spec")
		if spec["content"] != "hello world" {
			t.Errorf("expected content 'hello world', got %v", spec["content"])
		}
	})

	// List
	t.Run("List", func(t *testing.T) {
		obj, err := rest.List(ctx, nil)
		if err != nil {
			t.Fatalf("List failed: %v", err)
		}

		list := obj.(*unstructured.UnstructuredList)
		if len(list.Items) != 1 {
			t.Errorf("expected 1 item, got %d", len(list.Items))
		}
	})

	// Update
	t.Run("Update", func(t *testing.T) {
		updated := &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "test.io/v1",
				"kind":       "File",
				"metadata": map[string]interface{}{
					"name":      "test-file",
					"namespace": "default",
				},
				"spec": map[string]interface{}{
					"content": "updated content",
				},
			},
		}

		data, _ := json.Marshal(updated)
		objInfo := &testUpdatedObjectInfo{data: data}

		obj, _, err := rest.Update(ctx, "test-file", objInfo, nil, nil, false, &metav1.UpdateOptions{})
		if err != nil {
			t.Fatalf("Update failed: %v", err)
		}

		u := obj.(*unstructured.Unstructured)
		spec, _, _ := unstructured.NestedMap(u.Object, "spec")
		if spec["content"] != "updated content" {
			t.Errorf("expected content 'updated content', got %v", spec["content"])
		}
	})

	// Delete
	t.Run("Delete", func(t *testing.T) {
		_, deleted, err := rest.Delete(ctx, "test-file", nil, &metav1.DeleteOptions{})
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}

		if !deleted {
			t.Error("expected deleted to be true")
		}

		// Verify it's gone
		_, err = rest.Get(ctx, "test-file", &metav1.GetOptions{})
		if err == nil {
			t.Error("expected error after delete")
		}
	})
}

func TestIntegration_Watch(t *testing.T) {
	p, dataDir := setupFileProvider(t)
	rest := shellregistry.NewREST(p)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Create a file before watching
	testFile := filepath.Join(dataDir, "existing.json")
	testData := `{"apiVersion":"test.io/v1","kind":"File","metadata":{"name":"existing","namespace":"default"},"spec":{"content":"pre-existing"}}`
	os.WriteFile(testFile, []byte(testData), 0644)

	watcher, err := rest.Watch(ctx, nil)
	if err != nil {
		t.Fatalf("Watch failed: %v", err)
	}
	defer watcher.Stop()

	// Should receive ADDED event for existing file
	select {
	case event := <-watcher.ResultChan():
		if event.Type != "ADDED" {
			t.Errorf("expected ADDED event, got %s", event.Type)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for watch event")
	}
}

func TestIntegration_NotFound(t *testing.T) {
	p, _ := setupFileProvider(t)
	rest := shellregistry.NewREST(p)

	ctx := context.Background()

	_, err := rest.Get(ctx, "nonexistent", &metav1.GetOptions{})
	if err == nil {
		t.Fatal("expected error for nonexistent resource")
	}
}

func TestIntegration_Conflict(t *testing.T) {
	p, _ := setupFileProvider(t)
	rest := shellregistry.NewREST(p)

	ctx := context.Background()

	input := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "test.io/v1",
			"kind":       "File",
			"metadata": map[string]interface{}{
				"name":      "conflict-test",
				"namespace": "default",
			},
			"spec": map[string]interface{}{
				"content": "first",
			},
		},
	}

	// Create first
	_, err := rest.Create(ctx, input, nil, &metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("First create failed: %v", err)
	}

	// Try to create again - should conflict
	_, err = rest.Create(ctx, input, nil, &metav1.CreateOptions{})
	if err == nil {
		t.Fatal("expected conflict error on second create")
	}
}

// testUpdatedObjectInfo implements rest.UpdatedObjectInfo for tests
type testUpdatedObjectInfo struct {
	data []byte
}

func (i *testUpdatedObjectInfo) Preconditions() *metav1.Preconditions {
	return nil
}

func (i *testUpdatedObjectInfo) UpdatedObject(ctx context.Context, oldObj runtime.Object) (runtime.Object, error) {
	obj := &unstructured.Unstructured{}
	if err := json.Unmarshal(i.data, obj); err != nil {
		return nil, err
	}
	return obj, nil
}

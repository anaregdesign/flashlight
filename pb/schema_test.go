package pb_test

import (
	"io/fs"
	"os"
	"path"
	"testing"

	// Register the descriptors for the one supported Flashlight schema.
	_ "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/reflect/protoregistry"
)

func TestSingleProtobufNamespace(t *testing.T) {
	// Walk local sources so a second package cannot escape the check by
	// generating bindings in a directory that this test never imports.
	err := fs.WalkDir(os.DirFS("proto"), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || path.Ext(name) != ".proto" {
			return nil
		}
		file, err := protoregistry.GlobalFiles.FindFileByPath(name)
		if err != nil {
			t.Errorf("%s must be generated in flashlight.v1: %v", name, err)
		} else if file.Package() != "flashlight.v1" {
			t.Errorf("%s declares %s, want flashlight.v1", name, file.Package())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

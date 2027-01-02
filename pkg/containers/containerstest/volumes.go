package containerstest

import (
	"context"
	"testing"

	"github.com/6cclab/stackyard/pkg/containers"
)

// RemoveVolumes deletes the volumes a Docker test's service made, when the
// test ends. Call it before registering the service's own cleanup, so that it
// runs after the service has stopped its containers. names are volumes that
// carry no label.
func RemoveVolumes(t testing.TB, stateKey string, names ...string) {
	t.Helper()
	d := &containers.Docker{}
	t.Cleanup(func() {
		ctx := context.Background() // the test's own has ended
		if err := d.RemoveVolumes(ctx, map[string]string{containers.LabelState: stateKey}); err != nil {
			t.Errorf("remove the test's volumes: %v", err)
		}
		for _, name := range names {
			if err := d.RemoveVolume(ctx, name); err != nil {
				t.Errorf("remove the test's volume: %v", err)
			}
		}
	})
}

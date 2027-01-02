package run

import (
	"context"
	"slices"
	"strings"
	"testing"

	runapi "cloud.google.com/go/run/apiv2"
	"cloud.google.com/go/run/apiv2/runpb"
	"google.golang.org/api/option"
	"google.golang.org/protobuf/proto"

	"github.com/6cclab/stackyard/pkg/containers"
)

// With IAM enforced, every kind of container calls Pub/Sub at an address that
// stands for its own service account.
func TestContainersCallAsTheirAccount(t *testing.T) {
	const account = "web@my-project.iam.gserviceaccount.com"
	const host = "web.at.my-project.iam.gserviceaccount.com.caller.gcp-local.internal"
	ctx := context.Background()
	check := func(t *testing.T, c containers.Container, host string) {
		t.Helper()
		if c.Env["PUBSUB_EMULATOR_HOST"] != host+":9002" {
			t.Errorf("%s: Pub/Sub at %s, want %s", c.Name, c.Env["PUBSUB_EMULATOR_HOST"], host)
		}
		if !slices.Equal(c.Hosts, []string{host}) {
			t.Errorf("%s: hosts %v, want %s", c.Name, c.Hosts, host)
		}
	}
	open := func(t *testing.T) *env {
		return newEnvWith(t, func(o *Options) { o.CallAsAccount = true })
	}
	started := func(e *env) []containers.Container {
		e.rt.Mu.Lock()
		defer e.rt.Mu.Unlock()
		return slices.Clone(e.rt.Started)
	}

	t.Run("service", func(t *testing.T) {
		e := open(t)
		s := webService("web")
		s.Template.ServiceAccount = account
		e.create("web", s)
		if code, _ := e.call("GET", "", "/my-project/europe-west1/web"); code != 200 {
			t.Fatalf("call: %d", code)
		}
		check(t, started(e)[0], host)
	})
	t.Run("default account", func(t *testing.T) {
		e := open(t)
		e.create("web", webService("web"))
		e.call("GET", "", "/my-project/europe-west1/web")
		check(t, started(e)[0], strings.Replace(computeServiceAccount("my-project"), "@", ".at.", 1)+".caller.gcp-local.internal")
	})
	t.Run("job with a sidecar", func(t *testing.T) {
		e := open(t)
		g := newGate()
		e.rt.RunFunc = g.run
		j := jobOf("worker")
		j.Template.Template.ServiceAccount = account
		j.Template.Template.Containers = append(j.Template.Template.Containers, &runpb.Container{Name: "helper", Image: "sidecar"})
		e.runJob(e.createJob("report", j).Name, nil)
		check(t, g.next(t), host)
		all := started(e)
		if len(all) != 2 || !slices.Equal(all[0].Hosts, []string{host}) { // the network the others share
			t.Fatalf("started %+v", all)
		}
		check(t, all[1], host)
		close(g.release)
	})
	t.Run("worker pool", func(t *testing.T) {
		e := open(t)
		client, err := runapi.NewWorkerPoolsRESTClient(ctx, option.WithEndpoint(e.srv.URL), option.WithoutAuthentication())
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		op, err := client.CreateWorkerPool(ctx, &runpb.CreateWorkerPoolRequest{Parent: parent, WorkerPoolId: "background", WorkerPool: &runpb.WorkerPool{
			Scaling:  &runpb.WorkerPoolScaling{ManualInstanceCount: proto.Int32(1)},
			Template: &runpb.WorkerPoolRevisionTemplate{ServiceAccount: account, Containers: []*runpb.Container{{Image: "worker"}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		e.wait(op.Name())
		check(t, started(e)[0], host)
	})
}

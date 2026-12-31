package gcplocal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/6cclab/stackyard/pkg/local"
)

func TestGcloudOverrides(t *testing.T) {
	rs := &local.RunState{Services: []local.RunningService{
		{Name: "gateway", URL: "http://localhost:9000"},
		{Name: "storage", URL: "http://localhost:9001"},
		{Name: "secretmanager", URL: "http://localhost:9005"},
		{Name: "compute", URL: "http://localhost:9008"},
		{Name: "run", URL: "http://localhost:9006"},
		{Name: "bigtable", URL: "http://localhost:9020"},
	}}
	var got []string
	for _, o := range GcloudOverrides(rs) {
		got = append(got, o[0]+"="+o[1])
	}
	want := []string{
		// Paths are gcloud's base URLs for each API.
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_STORAGE=http://localhost:9001/storage/v1/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_RUN=http://localhost:9006/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_CLOUDBUILD=http://localhost:9000/cloudbuild/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_SECRETMANAGER=http://localhost:9005/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_COMPUTE=http://localhost:9008/compute/v1/",
		// gcloud's API names aren't always gcp-local's service names.
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_BIGTABLEADMIN=http://localhost:9020/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_CLOUDRESOURCEMANAGER=http://localhost:9000/resource_manager/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_SERVICEUSAGE=http://localhost:9000/service_usage/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_STORAGEINSIGHTS=http://localhost:9001/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_IAMCREDENTIALS=http://localhost:9000/iam_credentials/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_IAP=http://localhost:9000/iap/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_CLOUDIDENTITY=http://localhost:9000/cloud_identity/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_CLOUDBILLING=http://localhost:9000/cloud_billing/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_CERTIFICATEMANAGER=http://localhost:9000/certificate_manager/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_VPCACCESS=http://localhost:9000/vpc_access/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_NETWORKCONNECTIVITY=http://localhost:9000/network_connectivity/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_OSCONFIG=http://localhost:9000/os_config/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_DATASTREAM=http://localhost:9000/datastream/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_MEMORYSTORE=http://localhost:9000/memorystore/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_APIKEYS=http://localhost:9000/apikeys/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_FIREBASE=http://localhost:9000/firebase/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_FIREBASERULES=http://localhost:9000/firebaserules/",
		"CLOUDSDK_API_ENDPOINT_OVERRIDES_RUNTIMECONFIG=http://localhost:9000/runtimeconfig/",
		"CLOUDSDK_REGIONAL_ENDPOINT_MODE=regional-preferred",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Every service gcloud can reach has an override, or gcloud calls Google Cloud.
func TestEveryServiceHasAGcloudOverride(t *testing.T) {
	covered := map[string]bool{
		"database": true, // gcloud has no Realtime Database commands
	}
	for _, a := range gcloudAPIs {
		covered[a.service] = true
	}
	for _, s := range ServiceNames {
		if !covered[s] {
			t.Errorf("%s has no entry in gcloudAPIs", s)
		}
	}
}

func TestGcloudAPIsAreRealServices(t *testing.T) {
	for _, a := range gcloudAPIs {
		found := false
		for _, s := range ServiceNames {
			found = found || s == a.service
		}
		if !found || !strings.HasPrefix(a.path, "/") || !strings.HasSuffix(a.path, "/") {
			t.Errorf("%s: %s", a.property, fmt.Sprint(a))
		}
	}
}

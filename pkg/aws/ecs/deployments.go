package ecs

import (
	"slices"
	"strings"
	"time"

	"github.com/6cclab/stackyard/pkg/aws/protocol"
)

// maxRollouts is how many of a service's deployments are kept. AWS keeps 90
// days of them.
const maxRollouts = 100

func (s *Service) registerDeployments() {
	s.register("ListServiceDeployments", false, listServiceDeployments)
	s.register("DescribeServiceDeployments", false, describeServiceDeployments)
}

// startRollout records the service deployment (ListServiceDeployments) that
// goes with a new entry in the service's deployments. It ends one that was
// still running.
func (svc *serviceRecord) startRollout(now time.Time, id string) {
	svc.endRollout(now, "STOPPED", "STOPPED", "A new deployment replaced this one.")
	// Both ARNs are the service's, with another type and the deployment's ID.
	arn := func(kind string) string {
		return strings.Replace(svc.Data.str("serviceArn"), ":service/", ":"+kind+"/", 1) + "/" + id
	}
	rollout := document{
		"serviceDeploymentArn": arn("service-deployment"), "targetServiceRevisionArn": arn("service-revision"),
		"serviceArn": svc.Data.str("serviceArn"), "clusterArn": svc.Data.str("clusterArn"), "status": "IN_PROGRESS",
		"createdAt": timestamp(now), "startedAt": timestamp(now), "updatedAt": timestamp(now),
		"deploymentConfiguration": svc.Data.obj("deploymentConfiguration"),
	}
	for _, previous := range svc.Rollouts {
		if previous.str("status") == "SUCCESSFUL" {
			rollout["sourceRevision"] = previous.str("targetServiceRevisionArn")
			break
		}
	}
	svc.Rollouts = append([]document{rollout}, svc.Rollouts...)
	svc.Rollouts = svc.Rollouts[:min(maxRollouts, len(svc.Rollouts))]
}

// endRollout ends the running service deployment, if there is one, with
// status, or with rolledBack if it was rolling back. reason is why, or "".
func (svc *serviceRecord) endRollout(now time.Time, status, rolledBack, reason string) {
	if len(svc.Rollouts) == 0 {
		return
	}
	rollout := svc.Rollouts[0]
	switch rollout.str("status") {
	case "IN_PROGRESS":
	case "ROLLBACK_IN_PROGRESS":
		status = rolledBack
	default:
		return
	}
	rollout["status"], rollout["updatedAt"] = status, timestamp(now)
	if status == "STOPPED" {
		rollout["stoppedAt"] = timestamp(now)
	}
	rollout["finishedAt"] = timestamp(now)
	if reason != "" {
		rollout["statusReason"] = reason
	}
}

// failRollout marks the running service deployment as failed by the circuit
// breaker: rolling back to the revision of a previous deployment, or ended.
func (svc *serviceRecord) failRollout(now time.Time, rollback bool, previous *deployment) {
	const reason = "Service deployment rolled back because the circuit breaker threshold was exceeded."
	switch {
	case !rollback:
		svc.endRollout(now, "STOPPED", "STOPPED", "Service deployment stopped because the circuit breaker threshold was exceeded.")
	case previous == nil:
		svc.endRollout(now, "ROLLBACK_FAILED", "ROLLBACK_FAILED", "The circuit breaker threshold was exceeded, and there's no completed deployment to roll back to.")
	case len(svc.Rollouts) > 0:
		rollout := svc.Rollouts[0]
		rollout["status"], rollout["statusReason"], rollout["updatedAt"] = "ROLLBACK_IN_PROGRESS", reason, timestamp(now)
		rollout["rollback"] = document{"reason": reason, "startedAt": timestamp(now), "serviceRevisionArn": svc.revisionOf(previous)}
	}
}

// revisionOf is the ARN of the service revision a deployment runs.
func (svc *serviceRecord) revisionOf(dep *deployment) string {
	return strings.Replace(svc.Data.str("serviceArn"), ":service/", ":service-revision/", 1) + "/" + resourceName(dep.Data.str("id"))
}

func listServiceDeployments(_ protocol.Caller, state *regionState, in document) (document, error) {
	cluster, err := clusterFor(state, in.str("cluster"))
	if err != nil {
		return nil, err
	}
	svc := findService(state, cluster, in.str("service"))
	if svc == nil {
		return nil, bad("ServiceNotFoundException", "The specified service was not found.")
	}
	created, statuses := in.obj("createdAt"), in.strings("status")
	byARN := map[string]document{}
	var arns []string
	for _, rollout := range svc.Rollouts {
		at, _ := rollout["createdAt"].(float64)
		if after, ok := created["after"].(float64); ok && at < after {
			continue
		}
		if before, ok := created["before"].(float64); ok && at > before {
			continue
		}
		if len(statuses) > 0 && !slices.Contains(statuses, rollout.str("status")) {
			continue
		}
		arn := rollout.str("serviceDeploymentArn")
		byARN[arn] = rollout
		arns = append(arns, arn)
	}
	if _, ok := in["maxResults"]; !ok {
		in["maxResults"] = 20
	}
	out, err := paged(in, "serviceDeployments", arns)
	if err != nil {
		return nil, err
	}
	briefs := []document{}
	for _, arn := range out["serviceDeployments"].([]string) {
		brief := document{}
		copyFields(brief, byARN[arn], "serviceDeploymentArn", "targetServiceRevisionArn", "serviceArn", "clusterArn", "status", "statusReason", "createdAt", "startedAt", "finishedAt")
		briefs = append(briefs, brief)
	}
	out["serviceDeployments"] = briefs
	return out, nil
}

func describeServiceDeployments(_ protocol.Caller, state *regionState, in document) (document, error) {
	refs := in.strings("serviceDeploymentArns")
	if len(refs) < 1 || len(refs) > 20 {
		return nil, invalid("Specify between 1 and 20 service deployments.")
	}
	deployments, failures := []document{}, []document{}
	for _, ref := range refs {
		if view := rolloutView(state, ref); view != nil {
			deployments = append(deployments, view)
		} else {
			failures = append(failures, missing(ref))
		}
	}
	return document{"serviceDeployments": deployments, "failures": failures}, nil
}

// rolloutView is a service deployment as DescribeServiceDeployments returns
// it, or nil if there's none with that ARN.
func rolloutView(state *regionState, arn string) document {
	for _, svc := range state.Services {
		i := slices.IndexFunc(svc.Rollouts, func(r document) bool { return r.str("serviceDeploymentArn") == arn })
		if i < 0 {
			continue
		}
		rollout := svc.Rollouts[i]
		view := document{"sourceServiceRevisions": []document{}}
		copyFields(view, rollout, "serviceDeploymentArn", "serviceArn", "clusterArn", "status", "statusReason", "createdAt", "startedAt", "finishedAt",
			"stoppedAt", "updatedAt", "deploymentConfiguration", "rollback")
		tasks := tasksForService(state, svc)
		revision := func(arn string) document {
			running, pending := serviceCounts(tasks, "ecs-svc/"+resourceName(arn))
			requested := running + pending
			if len(svc.Deployments) > 0 && svc.revisionOf(svc.Deployments[0]) == arn {
				requested = svc.Data.num("desiredCount")
			}
			return document{"arn": arn, "requestedTaskCount": requested, "runningTaskCount": running, "pendingTaskCount": pending}
		}
		view["targetServiceRevision"] = revision(rollout.str("targetServiceRevisionArn"))
		if source := rollout.str("sourceRevision"); source != "" {
			view["sourceServiceRevisions"] = []document{revision(source)}
		}
		return view
	}
	return nil
}

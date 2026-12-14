package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
)

func runFixtureWorker(ctx context.Context, db database, id, backend, endpoint string) error {
	if err := db.registerWorker(ctx, localTenant, id, 1, []string{"fixture"}); err != nil {
		return err
	}
	wake := make(chan struct{}, 1)
	if backend != "" {
		go runWakeConsumer(ctx, db, backend, endpoint, wake)
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := fixtureIteration(ctx, db, id); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-wake:
		}
	}
}

func fixtureIteration(ctx context.Context, db database, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := db.reapTask(ctx, localTenant); err != nil {
		return err
	}
	lease, err := db.claimEligible(ctx, localTenant, id, 10*time.Second, "fixture")
	if err != nil || lease == nil {
		return err
	}
	running, err := db.mutateLease(ctx, localTenant, *lease, "start", 0)
	if errors.Is(err, errStaleLease) {
		return nil
	}
	if err != nil {
		return err
	}
	if running.State != "RUNNING" {
		return nil
	}
	if err := checkpointFixture(ctx, db, *running); err != nil && !errors.Is(err, errStaleLease) {
		return err
	}
	finished, err := db.mutateLease(ctx, localTenant, *running, "complete", 0)
	if errors.Is(err, errStaleLease) {
		return nil
	}
	if err == nil && finished.State == "SUCCEEDED" {
		log.Printf("fixture worker %s completed task %s", id, lease.TaskID)
	}
	return err
}

func checkpointFixture(ctx context.Context, db database, lease taskLease) error {
	const step = "fixture.evaluate.v1"
	prior, err := db.latestCheckpoint(ctx, localTenant, lease)
	if err != nil || (prior != nil && prior.Step == step) {
		return err
	}
	result, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.evaluate_fixture(%s,%s::uuid);",
		sqlText(localTenant), sqlText(lease.TaskID)))
	if err != nil {
		return err
	}
	_, err = db.saveCheckpoint(ctx, localTenant, lease, step, json.RawMessage(result))
	return err
}

package main

import (
	"context"
	"log"
	"time"
)

func runFixtureWorker(ctx context.Context, db database, id string) error {
	if err := db.registerWorker(ctx, localTenant, id, 1, []string{"fixture"}); err != nil {
		return err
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
	if err != nil {
		return err
	}
	_, err = db.mutateLease(ctx, localTenant, *running, "complete", 0)
	if err == nil {
		log.Printf("fixture worker %s completed task %s", id, lease.TaskID)
	}
	return err
}

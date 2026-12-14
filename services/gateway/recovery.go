package main

import (
	"context"
	"fmt"
)

func (db database) cancelRun(ctx context.Context, tenant, id string) (string, error) {
	out, err := db.query(ctx, fmt.Sprintf("SELECT agentdock.cancel_workflow_run(%s,%s::uuid);", sqlText(tenant), sqlText(id)))
	return string(out), err
}

package main

import (
	"context"
	"testing"
	"time"
)

func TestBrokerBenchmarkBudgets(t *testing.T) {
	if brokerSuiteBudget <= brokerContractBudget+12*brokerScenarioBudget {
		t.Fatal("suite budget must allow all scenarios and setup")
	}
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	scenario, stop := brokerScenarioContext(parent)
	defer stop()
	want, _ := parent.Deadline()
	got, ok := scenario.Deadline()
	if !ok || !got.Equal(want) {
		t.Fatal("scenario outlives its suite")
	}
}

package main

import (
	"fmt"
	"testing"
)

type baselineJob struct {
	tenant, cost, arrival, priority, deadline int
}

type baselineResult struct {
	service [2]int
	maxWait [2]int
}

// runSchedulingBaseline models one saturated worker with deterministic service
// durations. It measures policy behavior independently of database throughput.
func runSchedulingBaseline(policy string, workload []baselineJob, limit int) baselineResult {
	queue := append([]baselineJob(nil), workload...)
	var result baselineResult
	var deficit [2]int
	weights := [2]int{1, 3}
	now, cursor := 0, 0
	for range limit {
		best := -1
		if policy == "deficit" {
			for best == -1 {
				for i, job := range queue {
					if job.tenant == cursor {
						if job.cost <= deficit[cursor] {
							best = i
						}
						break
					}
				}
				if best == -1 {
					cursor = (cursor + 1) % len(weights)
					deficit[cursor] += weights[cursor]
				}
			}
			deficit[cursor] -= queue[best].cost
		} else {
			rank := func(job baselineJob) int {
				switch policy {
				case "priority-aging":
					return -job.priority - (now-job.arrival)/4
				case "weighted":
					return (result.service[job.tenant] + job.cost) * 3 / weights[job.tenant]
				case "deadline":
					return job.deadline
				default:
					return job.arrival
				}
			}
			for i, job := range queue {
				if best == -1 || rank(job) < rank(queue[best]) {
					best = i
				}
			}
		}
		job := queue[best]
		queue = append(queue[:best], queue[best+1:]...)
		result.service[job.tenant] += job.cost
		result.maxWait[job.tenant] = max(result.maxWait[job.tenant], now-job.arrival)
		now += job.cost
	}
	return result
}

func schedulerBaselineWorkload() []baselineJob {
	workload := make([]baselineJob, 0, 800)
	for i := range 400 {
		workload = append(workload,
			baselineJob{tenant: 0, cost: 1 + i%3, priority: 1, deadline: 10 + i},
			baselineJob{tenant: 1, cost: 2 + i%5, priority: 2, deadline: 20 + i},
		)
	}
	return workload
}

func TestSchedulerFairnessBaseline(t *testing.T) {
	workload := schedulerBaselineWorkload()
	for _, policy := range []string{"fifo", "priority-aging", "weighted", "deficit", "deadline"} {
		t.Run(policy, func(t *testing.T) {
			got := runSchedulingBaseline(policy, workload, 300)
			share := float64(got.service[1]) / float64(got.service[0]+got.service[1])
			t.Logf("service units=%v tenant-1 share=%.3f max wait among served jobs=%v", got.service, share, got.maxWait)
			switch policy {
			case "weighted", "deficit":
				if share < 0.73 || share > 0.77 {
					t.Fatalf("expected weighted service share near 0.75, got %.3f", share)
				}
			case "priority-aging":
				if got.service[0] != 0 {
					t.Fatal("expected a lower-priority tenant to starve under equal-age saturated demand")
				}
			}
		})
	}
}

func BenchmarkSchedulerFairnessBaseline(b *testing.B) {
	workload := schedulerBaselineWorkload()
	for _, policy := range []string{"fifo", "priority-aging", "weighted", "deficit", "deadline"} {
		b.Run(fmt.Sprintf("%s/mixed-cost", policy), func(b *testing.B) {
			for b.Loop() {
				runSchedulingBaseline(policy, workload, 300)
			}
		})
	}
}

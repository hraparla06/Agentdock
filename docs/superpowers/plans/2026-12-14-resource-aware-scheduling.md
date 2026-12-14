# Resource-aware scheduling

- Add a fixed workload for contrasting ranking policies and mixed costs.
- Add FIFO, strict priority, aging, and deadline ordering to the existing
  fenced claim path. Apply capability and pool filters before ordering.
- Add tenant/global admission limits and account for active lease slots
  and resource units in the claim transaction. Released leases free capacity.
- Add an internal shared-worker selector with weighted and deficit policies.
  The public worker coordinator retains tenant scope.
- Verify policy ordering, contention, resource limits, pool isolation, and
  fairness. Run the reproducible scheduler workload before both commits.

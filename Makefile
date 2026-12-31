.PHONY: check cluster capacity spike clean

check: ## format check, vet, tests
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...
	go test -race ./...

cluster: ## create the cluster and deploy the app
	./scripts/cluster-up.sh

capacity: ## measure rate_per_pod
	./scripts/capacity.sh

spike: ## 10x spike against the default CPU HPA
	./scripts/spike.sh

clean: ## delete the cluster
	kind delete cluster --name headroom

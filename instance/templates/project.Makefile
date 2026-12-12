GO ?= go
export GOWORK := off

.PHONY: test build generate render render-argocd

test:
	$(GO) test -count=1 ./...
	@$(GO) run ./instance check

build:
	$(GO) build -o /dev/null ./instance

# Refresh the instance after editing project.json or image-pins.json.
generate:
	@$(GO) run ./instance generate

render:
	@$(GO) run ./instance render

# Review separately. This lives in the control namespace.
render-argocd:
	@$(GO) run ./instance render-argocd

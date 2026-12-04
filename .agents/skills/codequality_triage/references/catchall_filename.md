# `catchall_filename`

## Why This Rule Exists

Generic filenames (`util.go`, `helpers.go`, `common.go`, `misc.go`, `shared.go`) quickly turn into low-cohesion dumping grounds where future contributors struggle to find or place domain logic.

## Common Causes and How to Respond

### A cohesive module was given a placeholder filename

Rename the file (and its companion `*_test.go`) after the specific domain concept, data structure, or pipeline stage it implements (for example, `time_range.go`, `log_filter.go`, `yaml_loader.go`).

### Unrelated helpers were pooled together during a refactor

Move each helper into the domain file that owns the relevant type or workflow, or split the helpers into two or more focused domain-named files.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

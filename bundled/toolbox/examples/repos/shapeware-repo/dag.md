---
name: hello-app
description: Lifecycle of the hello-app fixture.
type: dag
default: run
---

# hello-app: lifecycle

## Tasks

### source
Nothing to fetch.
Effects: read
Band: none

```bash
echo "source: this folder"
```

### build
Nothing to build.
Effects: read
Band: none

```bash
echo "build: nothing to build"
```

### test
Nothing to test.
Effects: read
Band: none

```bash
echo "test: nothing to test"
```

### install
Nothing to install.
Effects: read
Band: none

```bash
echo "install: nothing to install"
```

### run
Greet the name in ARGS.
Effects: read
Band: none

```bash
echo "hello ${ARGS:-world}"
```

# kb shapeware verification

## test

```sh
go test -count=1 ./pkg/kb -run 'TestKBSearch|TestKBPrepare|TestKBRingIsolation|TestKBForgottenVectorsRemoved|TestKBBoundedSync|TestMCPSearch'
```

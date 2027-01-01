# kb shapeware verification

## test

```sh
go test -count=1 ./pkg/kb -run 'TestKBSearch|TestKBPrepare|TestKBRingIsolation|TestKBForgottenVectorsRemoved|TestKBBoundedSync|TestMCPSearch|TestRules|TestConfirmOffer'
go test -count=1 ./pkg/todo -run 'TestTodoDoneOffersKBConfirm'
go test -count=1 ./pkg/weave -run 'TestSprintAcceptOffersKBConfirm'
```

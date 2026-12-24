# note

POST adds the request body to the caller's notes. Both methods answer with the
app's version and every note so far.

```bsh
f="$BASHY_APP_DATA/notes.txt"
if [ "$REQUEST_METHOD" = POST ]; then
  printf '%s\n' "$BASHY_REQUEST_BODY" >> "$f"
fi
echo "version 1: $(tr '\n' ';' < "$f")"
```

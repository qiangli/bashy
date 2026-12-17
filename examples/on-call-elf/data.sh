# Shared parser for the policy and command registration.

read_yaml() {
  local file=$1 features
  [[ -f $file && -r $file ]] || return 1
  if features=$("$runner" commands yq --features 2>/dev/null) &&
    "$runner" jq -e '.available == true' >/dev/null 2>&1 <<< "$features"; then
    "$runner" yq -o=json '.' < "$file"
  else
    # Use bashy's YAML decoder and parse the example's fields below.
    "$runner" lens -f yaml -t json < "$file"
  fi
}

# Each parser validates the whole document before returning rows in file order.
read_actions() {
  read_yaml "$1" | "$runner" jq -r --argjson from_bashy "$2" '
    def token: type == "string" and test("^[a-z][a-z0-9_-]*$");
    def effects: type == "array" and all(.[]; token);
    if type == "array" and all(.[];
      (.name | token) and
      (.method | type == "string" and test("^[A-Z]+$")) and
      (.path | type == "string" and test("^/[^[:space:][:cntrl:]]*$")) and
      (.synopsis | type == "string" and length > 0 and (test("[[:cntrl:]]") | not)) and
      ($from_bashy or (.effects | effects))
    ) and (map(.name) | length == (unique | length))
    then .[] | [.name, .method, .path, .synopsis,
      (if $from_bashy then "" else .effects | join(" ") end)] | join("\t")
    else error("expected an action list with unique names and valid fields")
    end'
}

read_watch() {
  read_yaml "$1" | "$runner" jq -r '
    if type == "array" and all(.[];
      (.name | type == "string" and test("^[a-z][a-z0-9_-]*$")) and
      (.host | type == "string" and test("^[A-Za-z0-9][A-Za-z0-9.-]*$")) and
      (.port | type == "number" and floor == . and . >= 1 and . <= 65535)
    ) and (map(.name) | length == (unique | length))
    then .[] | [.name, .host, .port] | @tsv
    else error("expected a site list with unique names, hosts and ports")
    end'
}

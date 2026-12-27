# One JSON object a page, from a reference page of docs.slack.dev as Markdown: what its front
# matter states (a method's name, HTTP method, rate tier and scopes by kind of token; an
# event's name, scopes and APIs; a scope's name and kinds of token), a method's arguments
# (name, type, whether required) and the names of its errors and warnings. Facts only: no
# summary, description or example is taken. Run by refresh.sh, a page at a time.
function q(s) { gsub(/\\/, "\\\\", s); gsub(/"/, "\\\"", s); return "\"" s "\"" }
function unq(s) { sub(/^ *"?/, "", s); sub(/"? *$/, "", s); return s }
function add(list, v) { return list (list == "" ? "" : ",") v }
BEGIN { fm = 0; section = "" }
/^---$/ && fm < 2 { fm++; next }
fm == 1 {
  if ($0 ~ /^[a-z_]+:/) {
    key = $0; sub(/:.*/, "", key)
    val = $0; sub(/^[a-z_]+: */, "", val)
    if (val != "") scalar[key] = unq(val)
    next
  }
  if ($0 ~ /^  [a-z_]+: \[/) { # scopes of a method: `  bot: ["a", "b"]`
    kind = $0; sub(/^  /, "", kind); sub(/:.*/, "", kind)
    val = $0; sub(/^  [a-z_]+: /, "", val)
    maps[key] = add(maps[key], q(kind) ":" val)
    next
  }
  if ($0 ~ /^  - /) { val = $0; sub(/^  - /, "", val); lists[key] = add(lists[key], q(unq(val))); next }
  next
}
/^## / { section = $2; next }
/^### Warnings/ { section = "Warnings"; next }
section == "Arguments" && /^\*\*`[^`]+`\*\*/ {
  name = $0; sub(/^\*\*`/, "", name); sub(/`.*/, "", name)
  rest = $0; sub(/^\*\*`[^`]+`\*\*/, "", rest)
  type = ""
  if (rest ~ /^`/) { type = rest; sub(/^`/, "", type); sub(/`.*/, "", type) }
  req = (rest ~ /Required$/) ? "true" : "false"
  args = add(args, "{\"name\":" q(name) (type == "" ? "" : ",\"type\":" q(type)) ",\"required\":" req "}")
  next
}
(section == "Errors" || section == "Warnings") && /^`[a-z0-9_.:-]+`$/ {
  name = $0; gsub(/`/, "", name)
  if (section == "Errors") errors = add(errors, q(name)); else warnings = add(warnings, q(name))
}
END {
  out = "\"page\":" q(scalar["url"]) ",\"subtype\":" q(scalar["subtype"])
  split("method_name http_method rate_limit event_name scope_name", keys, " ")
  for (i = 1; i <= 5; i++) if (keys[i] in scalar) out = out "," q(keys[i]) ":" q(scalar[keys[i]])
  if ("scopes" in maps) out = out ",\"scopes\":{" maps["scopes"] "}"
  split("scopes apis token_types", keys, " ")
  for (i = 1; i <= 3; i++) if (keys[i] in lists) out = out "," q(keys[i]) ":[" lists[keys[i]] "]"
  if (scalar["subtype"] == "method") out = out ",\"args\":[" args "],\"errors\":[" errors "],\"warnings\":[" warnings "]"
  print "{" out "}"
}

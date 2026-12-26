# How lib.sh's registry exchanges are read and redacted, before redact.jq
# (docs/raw-captures.md#redactions). Only definitions: `include "registry";`.
# Nothing here fails on an answer it doesn't know: what it can't name, it redacts.

def redacted: "<redacted>";

# What a registry's token looks like: base64 of "v1:...".
def registry_token: "\\bdjE6[A-Za-z0-9+/_-]{8,}={0,2}";

def from_base64: gsub("-"; "+") | gsub("_"; "/") | try @base64d catch "";

# The claims of a JWT that are times, or null.
def jwt_times:
  if test("^eyJ[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]*$") then
    (split(".")[1] | from_base64 | (try fromjson catch null)
      | if type == "object" then {nbf, iat, exp} | with_entries(select(.value | type == "number")) else null end)
  else null end;

# signed_time($name): the moment, in epoch seconds, that a signed URL's
# parameter says, or null. "x-amz-expires" is a length and has no moment.
def signed_time($name):
  gsub("%3[Aa]"; ":")
  | if ($name | test("^(st|se|skt|ske)$")) and test("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}(:[0-9]{2}([.][0-9]+)?)?Z$") then
      (sub("[.][0-9]+Z$"; "Z") | sub("(?<m>T[0-9]{2}:[0-9]{2})Z$"; .m + ":00Z") | try fromdate catch null)
    elif $name == "x-amz-date" and test("^[0-9]{8}T[0-9]{6}Z$") then (try (strptime("%Y%m%dT%H%M%SZ") | mktime) catch null)
    elif $name == "expires" and test("^[0-9]{10}$") then tonumber
    else null end;

# A query as [{name, value, kept}]: kept is what is written for it. Only times
# that look like times are written as they are.
def params:
  ltrimstr("?") | split("&") | map(
    (index("=")) as $i
    | (if $i then .[:$i] else "" end) as $n | (if $i then .[$i + 1:] else . end) as $v
    # With no value, the "name" may be all of a signature and its padding.
    | (if ($n | test("^[A-Za-z][A-Za-z0-9_.-]{0,39}$")) and ($v | test("^=*$") | not) then $n else redacted end) as $name
    | {name: $name, value: (if $name == $n then $v else . end),
       kept: (if ($v | signed_time($n | ascii_downcase)) or (($n | ascii_downcase) == "x-amz-expires" and ($v | test("^[0-9]{1,7}$"))) then $v
              else ($v | jwt_times) as $t
                | if $t and ($t | length) > 0 then "<redacted," + ($t | to_entries | map("\(.key)=\(.value | floor)") | join(",")) + ">" else redacted end end)});
def kept_query: if . == null or . == "" or . == "?" then . // "" else "?" + (params | map("\(.name)=\(.kept)") | join("&")) end;

# A path's segment is kept if it is a digest or is made of words and numbers.
def plain_segment: test("^(sha256(:|%3[Aa])[0-9a-f]{64}|[@_]?([a-z]{1,20}[0-9]{0,4}|v?[0-9]{1,8})([._-]([a-z]{1,20}[0-9]{0,4}|v?[0-9]{1,8}))*|)$"; "i");
def kept_path: split("/") | map(if plain_segment then . else "<\(length) characters>" end) | join("/");

def url_parts: capture("^(?<origin>https?://[^/?#]*)?(?<path>[^?#]*)(?<query>\\?[^#]*)?(?<fragment>#.*)?$");

# signed_url: a redirect's Location, and the URL of the request that follows it.
def signed_url:
  (try url_parts catch null) as $u
  | if $u == null then redacted
    else (($u.origin // "") | if test("^(https?://[A-Za-z0-9.-]+(:[0-9]+)?)?$") then . else "https://" + redacted end)
      + ($u.path | kept_path) + ($u.query | kept_query)
      + (if $u.fragment then "#" + redacted else "" end) end;

# Values that nothing else says, to look for wherever else they may be: long
# ones with a digit, as a signature is and a media type isn't.
def telling: select(length >= 16 and test("[0-9]") and test("^[A-Za-z0-9+/=_.%~-]+$"));
def unescaped: gsub("%2[Bb]"; "+") | gsub("%2[Ff]"; "/") | gsub("%3[Dd]"; "=");
def url_secrets:
  (try url_parts catch null) as $u
  | if $u == null then [.] else
      [($u.path | split("/")[] | select(plain_segment | not)),
       (($u.query // "") | params[] | select(.kept != .value) | .value)] end
  | [.[] | (., unescaped) | telling] | unique;

# scrub($secrets): any string an answer has. A URL's query is redacted whatever
# it is, so an unknown way of signing one is too.
def scrub($secrets):
  gsub("(?<u>https?://[^\\s\"'<>?\\\\]+)(?<q>\\?[^\\s\"'<>\\\\]*)"; .u + (.q | kept_query))
  | reduce $secrets[] as $s (.; if contains($s) then split($s) | join(redacted) else . end)
  | gsub(registry_token; "<redacted token>");

# answer: status, headers, body and the head's length, of what `curl -i` wrote.
def answer($skipped):
  (index("\r\n\r\n") // error("no head")) as $i
  | .[:$i] as $head | .[$i + 4:] as $rest
  | ($head | split("\r\n")) as $lines
  | ($lines[0] | split(" ")[1] | tonumber) as $status
  | if $status < 200 then $rest | answer($skipped + $i + 4)
    else {status: $status, body: $rest, head_bytes: ($skipped + $i + 4),
          headers: ($lines[1:] | map(capture("^(?<n>[^:]+):[ ]?(?<v>.*)$") | [(.n | ascii_downcase), .v]))} end;

# content_digests($url): of an answer, the digests that what was pushed would
# have: the one its URL asks for, and the one it says it has. They are claims,
# for lib.sh to hold against the body's bytes. An error was never pushed, so it
# has none, whatever it says.
def content_digests($url):
  if .status != 200 then [] else
    [($url | (try url_parts catch null) | .path // "" | split("/") | last // "" | gsub("%3[Aa]"; ":")),
     (.headers[] | select(.[0] == "docker-content-digest") | .[1])]
    | map(select(test("^sha256:[0-9a-f]{64}$"))) | unique end;

# exchange: from {meta, url, raw (base64), secrets} to {saved, status, location,
# token, secrets, head_bytes, digests}. saved is the file's; the rest stays in
# memory.
def exchange:
  .meta as $m | .url as $url
  | (.raw | @base64d | answer(0)) as $a
  | ([$a.headers[] | select(.[0] == "location") | .[1]][0]) as $location
  | ($a.status >= 300 and $a.status < 400) as $redirects
  | ($a.body | if . == "" then null else . as $s | try fromjson catch $s end) as $body
  | (if $m.asks_token and ($body | type) == "object" then $body | del(.expires_in, .issued_at, .scope, .errors) else {} end) as $given
  | ([$given.token, $given.access_token | strings][0]) as $token
  | ((.secrets + [$given | .. | strings | select(length >= 8)]
      + (if $m.signed then $url | url_secrets else [] end)
      + (if $redirects and $location then $location | url_secrets else [] end)) | unique) as $secrets
  | {status: $a.status, head_bytes: $a.head_bytes, token: $token, secrets: $secrets,
     digests: ($a | content_digests($url)),
     location: (if $redirects then $location else null end),
     saved: {
       kind: "exchange", captured_at: $m.at, persona: $m.persona,
       request: {
         method: $m.method, url: (if $m.signed then $url | signed_url else $url end),
         headers: ((if $m.accept == null then [] else [["accept", $m.accept]] end) + [["user-agent", $m.user_agent]]
                   + (if $m.authorization == null then [] else [["authorization", $m.authorization]] end)),
         body: null},
       response: {
         status: $a.status,
         headers: ($a.headers | map(
           if .[0] == "location" and $redirects then [.[0], (.[1] | signed_url)]
           # Secrets by their name, and which edge is nearest the caller.
           elif .[0] | test("cookie|signature|secret|credential|password|(^|-)token(-|$)|^authorization$|^x-served-by$|^cf-ray$") then [.[0], redacted]
           else [.[0], (.[1] | scrub($secrets))] end)),
         body: (if $given != {} then
                  $body | with_entries(
                    if .key | IN("expires_in", "issued_at", "scope", "errors") then .
                    elif .value == $token then .value = "<the token of \($m.number)>"
                    else .value = redacted end)
                elif $m.asks_token and $a.status < 300 and ($body | type) != "object" and $body != null then redacted
                else $body end
                | walk(if type == "string" then (if . == "<the token of \($m.number)>" then . else scrub($secrets) end) else . end))}}};

def minutes: (. / 60 | round) | if . == 0 then "within a minute of" elif . > 0 then "\(.) min after" else "\(-.) min before" end;

# as_time($now): what a number is, if it is a moment within 400 days of now.
def as_time($now):
  tonumber as $n
  | first(({seconds: 1, milliseconds: 1000, microseconds: 1000000, nanoseconds: 1000000000} | to_entries[])
          | {unit: .key, at: ($n / .value)} | select((.at - $now) | fabs < 34560000)) // null;

# describe_token: a sentence on {token, repository, now, earlier}, with nothing in
# it that would give the token back: a number is said by its length and, if it is
# a time, to the minute.
def token_fields: from_base64 | if test("^[\\x20-\\x7e]+$") then split(":") else null end;
def describe_token:
  .now as $now | .repository as $repository | .earlier as $earlier
  | (.token | token_fields) as $f
  | (.token | jwt_times) as $jwt
  | (if $jwt then "a JWT, whose times are " + ($jwt | to_entries | map("\(.key) \(.value - $now | minutes) the request") | join(", "))
     elif $f == null then "\(.token | length) characters that aren't base64 of text"
     else "base64 of \($f | length) fields with : between them: " + ($f | map(
         if test("^v[0-9]{1,3}$") then "\"\(.)\""
         elif . == $repository then "the repository asked for"
         elif . == "" then "nothing"
         elif test("^[0-9]{1,30}$") then
           (as_time($now)) as $t
           | "a number of \(length) digits" + (if $t then ", as \($t.unit) \($t.at - $now | minutes) the request" else ", no time near now" end)
         else "\(length) characters, left out" end) | join("; ")) end)
  + (if $earlier == null then ""
     elif $earlier == .token then ". It is the token given before"
     else ($earlier | token_fields) as $e
       | ". It isn't the token given before" + (if $f and $e and ($f | length) == ($e | length) then
           ": " + ([range($f | length) as $i | select($f[$i] != $e[$i])
             | if ($f[$i] | test("^[0-9]{1,30}$")) and ($e[$i] | test("^[0-9]{1,30}$")) then
                 ($f[$i] | as_time($now)) as $a | ($e[$i] | as_time($now)) as $b
                 | "field \($i + 1) is " + (if $a and $b then "\($a.at - $b.at | round) s later" else "another number" end)
               else "field \($i + 1) differs" end] | join(", ")) else "" end) end);

# describe_location: a redirect's URL {location, now}: its times against now.
def describe_location:
  .now as $now | (.location | try url_parts catch null) as $u
  | if $u == null then "a Location that isn't a URL" else
      (($u.query // "") | if . == "" then [] else params end) as $p
      | "the URL's parameters: " + (if $p == [] then "none" else $p | map(.name) | join(", ") end) + ". Its times: "
        + ([$p[] | (.name | ascii_downcase) as $n
            | (.value | signed_time($n)) as $t
            | if $t then "\(.name) is \($t - $now) s from the request"
              elif $n == "x-amz-expires" and .kept == .value then "\(.name) is \(.value) s"
              else (.name) as $name | (.value | jwt_times) // {} | to_entries[] | "\($name)'s \(.key) is \(.value - $now | floor) s from the request" end]
           | if . == [] then "none seen" else join(", ") end) end;

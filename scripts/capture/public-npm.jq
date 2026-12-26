# What is kept of an answer of npm's registry or its downloads API (public-npm.sh,
# docs/public-npm.md), after redact.jq. A person is a number, the same one through
# a run, and what no question needs is left out:
# - who published, maintains, wrote or starred a package is "<user N>", in any
#   other string too, with no address or page. An account that is a machine's or
#   an organisation's (robots) keeps its name;
# - a readme, a description and any string over 400 characters is its length, and
#   an address of a homepage, a repository, bugs or funding is left out;
# - a packument has every member's name (members), and of its versions the first,
#   the last, those that a tag is on and one that is deprecated, with how many
#   there are; so has "time". Of a version's manifest are kept its members' names
#   and those that the registry or npm's client adds;
# - a list of days or of versions' downloads is its first and last three, with how
#   many there are and their sum, and so is a list of packages by access; a list
#   of search results is its first three;
# - a cookie, and the edge nearest the caller, are "<redacted>".
def robots: ["GitHub Actions", "npm", "npm-robot", "npm-cli-ops", "npm-support", "npmjs-security", "types"];
def machine_addresses: ["npm-oidc-no-reply@github.com"];

# An account, in any of the shapes npm has: {name, email}, {username, email}.
def accounts:
  [.. | objects | (._npmUser?, .publisher?, .approver?, .actor?, .maintainers[]?, .author?, .contributors[]?, .unpublished?.maintainers[]?)
    | if type == "object" then (.name?, .username?) elif type == "string" then (capture("^(?<n>[^<(]+)").n | gsub("\\s+$"; "")) else empty end | strings]
  + [.. | objects | .users? | objects | keys[]]
  | map(select(length > 1)) | unique - robots;
# Who has which access to a package, or which role in an organisation or a team.
def roster: (.request.url | test("/collaborators$|/-/(org|team)/.*/user")) and .response.status == 200;
def people($had): [(.response.body | accounts[]), (if roster and (.response.body | type) == "object" then .response.body | keys[] else empty end)] | map(select(IN(robots[]) | not)) | reduce .[] as $l ($had; if has($l) then . else .[$l] = (length + 1) end);

def length_only: if type == "string" then "<\(length) characters>" else . end;
def person($users):
  if type == "object" then
    with_entries(
      if .key == "name" or .key == "username" then .value |= (if IN(robots[]) then . elif type == "string" then "<user \($users[.] // "?")>" else . end)
      elif .key == "email" then .value |= (if IN(machine_addresses[]) then . else "<email>" end)
      elif .key == "url" then .value = "<url>"
      else . end)
  elif type == "string" then "<a person>" else . end;
def ends: if length > 6 then .[:3] + .[-3:] else . end;
def kept_member: IN("name", "version", "license", "dist", "deprecated", "_id", "_rev", "_npmUser", "_npmVersion", "_nodeVersion", "_hasShrinkwrap",
  "_from", "_resolved", "_npmOperationalInternal", "maintainers", "author", "contributors", "directories", "hasInstallScript", "gypfile", "engines", "publishConfig", "bin", "readmeFilename");
def manifest: {members: keys_unsorted} + with_entries(select(.key | kept_member));
def packument:
  (.versions // {}) as $v
  | ([$v | to_entries[] | select(.value.deprecated)] | map(.key)) as $deprecated
  | (["created", "modified", "unpublished"] + ($v | keys_unsorted | [.[0], .[-1]]) + [."dist-tags"[]?][:8] + $deprecated[:1]) as $keep
  | {members: keys_unsorted} + with_entries(select(.key | IN("_id", "_rev", "name", "dist-tags", "versions", "time", "license", "readmeFilename", "maintainers", "author", "contributors", "modified", "users", "error")))
  | if .versions then .versions_count = ($v | length) | .deprecated_count = ($deprecated | length) | .versions |= with_entries(select(.key | IN($keep[])) | .value |= manifest) else . end
  | if .time then .time_count = (.time | length) | .time |= with_entries(select(.key | IN($keep[]))) else . end
  | if .users then .users = {count: (.users | length)} else . end;
def shaped:
  if type != "object" then .
  elif has("versions") or has("dist-tags") or (has("time") and has("_id")) then packument
  elif has("dist") and has("version") then manifest
  elif has("objects") then
    .count = (.objects | length) | .objects |= (.[:3] | map(if .package then .package |= (.description |= length_only | .links |= (if . then with_entries(.value = "<url>") else . end)) else . end))
  elif (.downloads | type) == "array" then .count = (.downloads | length) | .sum = ([.downloads[].downloads] | add) | .downloads |= ends
  elif (.downloads | type) == "object" then
    .count = (.downloads | length) | .sum = ([.downloads[]] | add) | .downloads |= (to_entries | ends | from_entries)
  elif has("attestations") then
    .attestations |= map(.bundle |= (.dsseEnvelope.statement = (.dsseEnvelope.payload | @base64d | try fromjson catch null) | .dsseEnvelope.payload |= length_only
      | .verificationMaterial.tlogEntries[]?.inclusionProof |= (.hashes |= "<\(length) hashes>")))
  elif length > 6 and all(.[]; type == "string") then {count: length, access: (to_entries | ends | from_entries)}
  else map_values(if type == "object" and has("downloads") then shaped else . end) end;
def reduced($users):
  (if roster then .response.body |= with_entries(.key |= (if IN(robots[]) then . else "<user \($users[.] // "?")>" end)) else . end)
  | .response.body |= (shaped | walk(
      if type == "object" then
        with_entries(
          if .key | IN("_npmUser", "publisher", "approver", "actor", "author") then .value |= person($users)
          elif (.key | IN("maintainers", "contributors")) and (.value | type) == "array" then .value |= map(person($users))
          else . end)
      elif type == "string" and length > 400 then length_only
      else . end)
    | walk(if type == "string" then
        reduce ($users | to_entries | sort_by(-(.key | length))[]) as $u (.;
          if ascii_downcase | contains($u.key | ascii_downcase) then
            gsub("(?<![A-Za-z0-9-])" + ($u.key | gsub("(?<c>[^A-Za-z0-9 ])"; "\\\(.c)")) + "(?![A-Za-z0-9-])"; "<user \($u.value)>"; "i")
          else . end)
      else . end))
  | .response.headers |= map(if .[0] | IN("set-cookie", "cf-ray", "x-served-by") then [.[0], "<redacted>"] else . end)
  | {kind, reduced: "scripts/capture/public-npm.jq"} + .;

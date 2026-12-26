# Redactions applied to every capture before it is saved (docs/raw-captures.md).
# They remove what identifies the machine that captured, nothing GitHub-shaped:
# - IPv4 addresses in any string (the anonymous rate-limit message names the
#   caller's IP) become <client ip>. With --argjson pushed true, as lib.sh says
#   of a registry's body that has the digest it goes by, the body keeps them:
#   they are what somebody pushed, a version of four parts say;
# - anything shaped like a GitHub token (ghp_, gho_, ghu_, ghs_, ghr_,
#   github_pat_) or a JWT (three base64url parts starting eyJ) becomes
#   <redacted token>, in case a response or header echoes a credential;
#   installation tokens since 2026-12 are ghs_<app id>_<JWT>, so the token
#   body may hold _ . and -;
# - with CAPTURE_REDACT_EMAILS=1, as the plans set it, for accounts that may be
#   somebody's own: every email address but GitHub's noreply ones and those at
#   example.com becomes <email>;
# - x-github-edge-region (the edge nearest the caller) becomes <redacted>.
def redact($addresses): walk(if type == "string" then
    (if $addresses then gsub("\\b(?:[0-9]{1,3}\\.){3}[0-9]{1,3}\\b"; "<client ip>") else . end)
    | gsub("\\b(?:gh[pousr]_[A-Za-z0-9_.-]{20,}|github_pat_[A-Za-z0-9_]{20,}|eyJ[A-Za-z0-9_-]+\\.eyJ[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+)"; "<redacted token>")
    | if env.CAPTURE_REDACT_EMAILS == "1" then
        gsub("(?<a>[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\\.[A-Za-z]{2,})"; if .a | test("@(users\\.noreply\\.github\\.com|github\\.com|example\\.com)$") then .a else "<email>" end)
      else . end
  else . end);
(if $ARGS.named.pushed == true then [.response.body | redact(false)] else [] end) as $kept
| redact(true)
| if $kept != [] then .response.body = $kept[0] else . end
| if .kind == "exchange" then
    .response.headers |= map(if .[0] == "x-github-edge-region" then [.[0], "<redacted>"] else . end)
  else . end

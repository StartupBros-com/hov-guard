# Muse Code has a file for each of its hooks, and starts this one before every tool.
input=$(cat)
case $input in *'"tool_name":"bash"'* | *'"tool_name": "bash"'*) ;; *) exit 0 ;; esac
printf '%s' "$input" | sh "${0%/*}/run.sh" --hook muse

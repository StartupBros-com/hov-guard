# Muse Code wants a file for each of its hooks, and starts this one before every tool. When one of
# the four changes, it runs none until the user approves the plugin again: leave them as they are.
input=$(cat)
case $input in *'"tool_name":"bash"'* | *'"tool_name": "bash"'*) ;; *) exit 0 ;; esac
printf '%s' "$input" | sh "${0%/*}/run.sh" --hook muse

do --env {
@PROXY_SETUP@
    let previous = ($env.__LAZYCLASH_MANUAL? | default {})
    mut saved = if ($previous.pid? == $nu.pid) { $previous.vars } else { {} }
    mut changes = {}
    for kind in [http_proxy https_proxy all_proxy no_proxy] {
        let names = ($env | columns)
        let match_name = ('(?i)^' + $kind + '$')
        let name = ($saved | columns | append $names | where {|n| $n =~ $match_name} | get -o 0 | default $kind)
        let present = ($name in $names)
        let current = ($env | get -o $name)
        let entry = ($saved | get -o $name)
        if ($entry != null) and ((not $present) or ($current != $entry.last)) { continue }
        let original = if $entry == null { {present: $present, old: $current} } else { $entry }
        let value = match $kind {
            all_proxy => ($http_url | str replace 'http://' 'socks5h://')
            no_proxy => {
                let base = ($original.old | default '')
                $env.LAZYCLASH_SHELL_BYPASS_BASE = $"manual:($nu.pid)|($base)"
                let entries = ($base | split row ',' | append ('@BYPASS@' | split row ',') | each {|x| $x | str trim} | where {|x| $x != ''} | uniq)
                if '*' in $entries { '*' } else { $entries | str join ',' }
            }
            _ => $http_url
        }
        $saved = ($saved | upsert $name ($original | upsert last $value))
        $changes = ($changes | upsert $name $value)
    }
    load-env $changes
    $env.__LAZYCLASH_MANUAL = {pid: $nu.pid, vars: $saved}
}
# RESTORE
do --env {
    let snapshot = ($env.__LAZYCLASH_MANUAL? | default {})
    if ($snapshot.pid? == $nu.pid) {
        for entry in ($snapshot.vars | transpose name state) {
            let name = $entry.name
            if ($name in ($env | columns)) and (($env | get -o $name) == $entry.state.last) {
                if $entry.state.present { load-env { $name: $entry.state.old } } else { hide-env $name }
            } else {
                print $"Kept ($name)"
            }
        }
        hide-env --ignore-errors LAZYCLASH_SHELL_BYPASS_BASE
        hide-env __LAZYCLASH_MANUAL
    } else { print 'No restore record in this shell.' }
}

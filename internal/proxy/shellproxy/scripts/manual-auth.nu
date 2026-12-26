    let http_url = (try { input --suppress-output 'Authenticated HTTP URL for 127.0.0.1:@PORT@ (hidden): ' } catch { return })
    if ($http_url | is-empty) { return }
    if $http_url !~ @AUTH_PATTERN@ {
        print --stderr 'Invalid authenticated loopback URL; proxy variables preserved.'
        return
    }

<?php
// AJAX backend for the MOTD settings page. Only fixed paths are written.
const MOTD_BIN = '/usr/local/bin/motd';
const MOTD_DIR = '/boot/config/plugins/motd';
const MOTD_CFG = '/boot/config/plugins/motd/config.yaml';

header('Content-Type: application/json');

function motd_reply(array $data, int $code = 200): void {
    http_response_code($code);
    // Invalid UTF-8 in the output (for example a device name) must not empty the reply
    $json = json_encode($data, JSON_INVALID_UTF8_SUBSTITUTE | JSON_UNESCAPED_UNICODE);
    echo $json !== false ? $json : '{"ok":false,"error":"Could not encode the reply"}';
    exit;
}

// Writes the config to a unique temp file next to MOTD_CFG and renames it over the
// old one, so a failed write never leaves a truncated config.yaml on the flash drive
// and concurrent saves do not share a file. Warnings are suppressed: they would
// break the JSON reply.
function motd_write_config(string $config): bool {
    $new = @tempnam(MOTD_DIR, 'config.');
    // tempnam falls back to the system temp dir, which is not on the flash drive
    if ($new === false || dirname($new) !== MOTD_DIR) {
        if ($new !== false) {
            @unlink($new);
        }
        return false;
    }
    $fh = @fopen($new, 'wb');
    if ($fh === false) {
        @unlink($new);
        return false;
    }
    $ok = @fwrite($fh, $config) === strlen($config) && @fflush($fh);
    if ($ok && function_exists('fsync')) {
        $ok = @fsync($fh);
    }
    $ok = @fclose($fh) && $ok;
    if (!$ok || !@rename($new, MOTD_CFG)) {
        @unlink($new);
        return false;
    }
    return true;
}

function motd_fail(string $msg, int $code = 200): void {
    motd_reply(['ok' => false, 'error' => $msg], $code);
}

function motd_run(string $args): array {
    $out = [];
    $rc = 0;
    exec('timeout 20 ' . escapeshellarg(MOTD_BIN) . ' ' . $args . ' 2>&1', $out, $rc);
    return [implode("\n", $out), $rc];
}

// Checks the layout sent by the form (JSON list of rows, each a list of module names) and
// encodes it again. The result is plain ASCII, escapeshellarg may drop other characters.
function motd_layout_arg($json): ?string {
    $rows = is_string($json) && strlen($json) <= 16384 ? json_decode($json, true) : null;
    if (!is_array($rows) || array_values($rows) !== $rows) {
        return null;
    }
    foreach ($rows as $row) {
        if (!is_array($row) || array_values($row) !== $row || array_filter($row, 'is_string') !== $row) {
            return null;
        }
    }
    $arg = json_encode($rows);
    return $arg !== false ? $arg : null;
}

if (($_SERVER['REQUEST_METHOD'] ?? '') !== 'POST') {
    motd_fail('Method not allowed', 405);
}
// CSRF: emhttp's local_prepend.php validates csrf_token on every POST and removes it from $_POST

$action = $_POST['action'] ?? '';
if (!in_array($action, ['preview', 'save', 'defaults', 'layout', 'set_layout'], true)) {
    motd_fail('Unknown action');
}
$config = $_POST['config'] ?? '';
if (!is_string($config)) {
    motd_fail('Invalid config');
}
if (strlen($config) > 65536) {
    motd_fail('Config too large');
}
$config = str_replace(["\r\n", "\r"], "\n", $config);

if (!is_file(MOTD_BIN) || !is_executable(MOTD_BIN)) {
    motd_fail('motd binary not found or not executable');
}

if ($action === 'defaults') {
    $out = [];
    $rc = 0;
    exec(escapeshellarg(MOTD_BIN) . ' --dump-config -c /nonexistent 2>/dev/null', $out, $rc);
    if ($rc !== 0) {
        motd_fail('Could not get defaults');
    }
    motd_reply(['ok' => true, 'output' => implode("\n", $out) . "\n"]);
}

$layoutArgs = '--layout';
if ($action === 'set_layout') {
    $layout = motd_layout_arg($_POST['display'] ?? null);
    if ($layout === null) {
        motd_fail('Invalid layout');
    }
    $layoutArgs = '--set-layout ' . escapeshellarg($layout);
}

$tmp = tempnam(sys_get_temp_dir(), 'motd');
if ($tmp === false || file_put_contents($tmp, $config) === false) {
    if ($tmp !== false) {
        @unlink($tmp);
    }
    motd_fail('Could not write temporary file');
}

$t = escapeshellarg($tmp);
if ($action === 'preview') {
    // motd --preview falls back to the defaults on a config error, so check it first
    [$output, $rc] = motd_run("--check-config -c $t");
    if ($rc !== 0) {
        $result = ['ok' => false, 'error' => $output !== '' ? $output : 'Invalid config'];
    } else {
        [$output, $rc] = motd_run("--preview --width 100 -c $t");
        if ($rc === 124) {
            $result = ['ok' => false, 'error' => 'Preview timed out', 'output' => $output];
        } elseif ($rc !== 0) {
            $result = ['ok' => false, 'error' => "Preview failed (exit code $rc)", 'output' => $output];
        } else {
            $result = ['ok' => true, 'output' => $output];
        }
    }
} elseif ($action === 'layout' || $action === 'set_layout') {
    // Neither writes the config file: set_layout returns the changed text for the editor
    [$output, $rc] = motd_run("$layoutArgs -c $t");
    $data = $rc === 0 ? json_decode($output, true) : null;
    if (is_array($data)) {
        $result = ['ok' => true] + $data;
    } else {
        $result = ['ok' => false, 'error' => $output !== '' ? $output : 'Could not read the layout'];
    }
} else { // save
    [$output, $rc] = motd_run("--check-config -c $t");
    if ($rc !== 0) {
        $result = ['ok' => false, 'error' => $output !== '' ? $output : 'Invalid config'];
    } elseif (!is_dir(MOTD_DIR) && !mkdir(MOTD_DIR, 0755, true) && !is_dir(MOTD_DIR)) {
        $result = ['ok' => false, 'error' => 'Could not create ' . MOTD_DIR];
    } elseif (!motd_write_config($config)) {
        $result = ['ok' => false, 'error' => 'Could not write ' . MOTD_CFG];
    } else {
        $result = ['ok' => true];
    }
}
@unlink($tmp);
motd_reply($result);

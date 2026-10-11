#!/usr/bin/env python3
"""Capability-only replay of the five blocked A20 subtasks, NOT an A20 benchmark.
Uses the unchanged opt-in matched bridge and only shipped typed MCP operations.
No model, selectors, caller JavaScript, credentials, or production account writes.
"""
import argparse
import json
from pathlib import Path
import urllib.request
import urllib.error


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--bridge', required=True)
    parser.add_argument('--output', required=True)
    args = parser.parse_args()
    observation = None
    objective = 'setup'
    results = {}

    def fetch(path, body=None):
        request = urllib.request.Request(args.bridge+path, data=None if body is None else json.dumps(body).encode(),
                                         headers={'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(request, timeout=60) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            raise RuntimeError(f'{path}: HTTP {error.code}: {error.read().decode()}') from error

    info = fetch('/info')
    platform, chat = info['fixture_url'], info['chat_url']

    def call(tool, params):
        nonlocal observation
        result = fetch('/call', {'objective': objective, 'tool': tool, 'args': params})
        if result.get('is_error') or result.get('isError') or result.get('error'):
            raise RuntimeError(f'{objective}: {tool}: {result.get("error", result.get("text"))}')
        if tool == 'browser_observe':
            observation = result
        elif result.get('observation'):
            observation = result['observation']
        elif tool in ('browser_act', 'browser_navigate'):
            observation = None
        return result

    def observe():
        return call('browser_observe', {})

    def navigate(url):
        call('browser_navigate', {'url': url})
        if observation is None:
            observe()

    def target(name, action, role=None):
        matches = [t for t in observation['targets'] if t['name'] == name and (role is None or t['role'] == role)]
        if len(matches) != 1 or action not in matches[0]['allowed_actions']:
            raise RuntimeError(f'{objective}: target {name}/{role} must uniquely admit {action}')
        return matches[0]['ref']

    def click(name, role=None):
        act([{'kind': 'click', 'ref': target(name, 'click', role)}])

    def fill(name, text):
        act([{'kind': 'fill', 'ref': target(name, 'fill'), 'text': text}])

    def act(actions):
        result = call('browser_act', {'observation_id': observation['observation_id'], 'actions': actions})
        if any(a['status'] != 'completed' for a in result['actions']):
            raise RuntimeError(f'{objective}: incomplete typed batch')
        if observation is None:
            observe()

    def verify_title(title):
        if observation['title'] != title:
            raise RuntimeError(f'{objective}: expected title {title}, got {observation["title"]}')

    def login(base, site):
        nonlocal objective
        objective = 'synthetic_'+site+'_login'
        navigate(base+'/')
        verify_title('Matched Human login')
        call('browser_auth_required', {'reason': 'caller_declared'})
        fetch('/login', {})  # Existing trusted app-role acceptance mechanism.
        fetch('/close-login', {'site': site})  # Existing synthetic human completion, not auth proof.
        navigate(base+'/')
        if observation['title'] == 'Matched Human login':
            raise RuntimeError('profile continuity failed after synthetic login')

    failure = None
    oracle = None
    try:
        login(platform, 'platform')
        login(chat, 'chat')

        objective = 'O5'
        navigate(platform+'/create')
        act([{'kind': 'fill', 'ref': target('Tunnel name', 'fill'), 'text': 'A20 matched'},
             {'kind': 'fill', 'ref': target('Description', 'fill'), 'text': 'Matched tunnel'}])
        click('Workspace', 'combobox')
        observe()
        fill('Search workspace', 'fixture-workspace')
        observe()
        click('Use exact workspace ID')
        click('Dismiss creation notice')
        click('Create tunnel', 'button')
        verify_title('Matched Tunnel created')
        results[objective] = 'PASS'

        objective = 'O7'
        navigate(platform+'/edit')
        for attempt in range(2):
            click('Dismiss notice')
            click('Configure workspace association')
            click('Associated workspace', 'combobox')
            observe()
            fill('Search associated workspace', 'fixture-workspace')
            observe()
            click('Use exact associated ID')
            click('Save changes')
            verify_title('Matched Tunnel details')
            persisted = 'Associated workspace: fixture-workspace' in observation['text_excerpt']
            if persisted != (attempt == 1):
                raise RuntimeError('first-save failure/second-save recovery condition changed')
            if not persisted:
                click('Edit again')
        results[objective] = 'PASS'

        objective = 'O8'
        navigate(platform+'/keys')
        click('Create new secret key')
        fill('Key label', 'A20 runtime')
        click('Project', 'combobox')
        observe()
        click('Fixture project')
        click('Expiration', 'combobox')
        observe()
        click('Never')
        click('Runtime permission')
        click('Create secret key')
        if 'Save your key' not in observation['text_excerpt']:
            raise RuntimeError('key result dialog missing')
        click('Done')
        if 'Runtime key configured' not in observation['text_excerpt']:
            raise RuntimeError('key configured state missing')
        results[objective] = 'PASS'

        objective = 'O11b'
        navigate(chat+'/conversation')
        text = ('Configure the local A20 fixture connection using the already selected Tunnel mode and the existing fixture workspace. '
                'Do not navigate to unrelated plugins, expose credentials, fetch files, or run host commands. '
                'Return on authentication, Policy approval, ambiguity, or a missing supported browser action. '
                'Verify the resulting server and account state rather than assuming submission means success. '
                'This is a bounded browser acceptance objective.')
        fill('Message', text)
        click('Send message')
        if 'CodeBridge tools discovered. health: daemon ok.' not in observation['text_excerpt']:
            raise RuntimeError('composer business-state verification failed')
        results[objective] = 'PASS'

        objective = 'O11c'
        navigate(chat+'/plugins')
        click('Add')
        click('Create custom MCP server')
        fill('Server name', 'A20 MCP')
        click('Connection', 'combobox')
        observe()
        click('Tunnel')
        click('Select tunnel', 'combobox')
        observe()
        click('A20 matched')
        click('Authentication', 'combobox')
        observe()
        click('No authentication')
        click('Trust this fixture server')
        click('Create server')
        verify_title('Matched Installed')
        if 'Installed: A20 MCP' not in observation['text_excerpt'] or 'Connected' not in observation['text_excerpt']:
            raise RuntimeError('server installed/connected state missing')
        results[objective] = 'PASS'
        oracle = fetch('/matched-oracle')
        required = ['tunnel_created', 'workspace_saved', 'runtime_key_created', 'message_sent', 'mcp_installed']
        if oracle['wrong_target_dispatches'] != 0 or not all(oracle['checkpoints'].get(x) for x in required):
            raise RuntimeError('independent business checkpoint/zero-wrong-target oracle failed')
    except Exception as error:
        failure = {'objective': objective, 'error': str(error)}
        results[objective] = 'FAIL'
        try:
            oracle = fetch('/matched-oracle')
        except Exception as oracle_error:
            failure['oracle_error'] = str(oracle_error)
    finally:
        record = fetch('/finish', {})
        record.update({'purpose': 'capability checks only; not a measured A20 rerun or freeze decision',
                       'objective_results': results, 'oracle': oracle, 'failure': failure})
        Path(args.output).write_text(json.dumps(record, indent=2)+'\n')
    print(json.dumps({'results': results, 'oracle': oracle, 'failure': failure}, sort_keys=True))
    if failure:
        raise SystemExit(1)


if __name__ == '__main__':
    main()

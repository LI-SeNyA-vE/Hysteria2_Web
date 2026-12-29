import test from 'node:test'
import assert from 'node:assert/strict'
import { dialogForLink, panelDestination, withoutDialog } from '../src/lib/dialogNavigation.ts'

const users = { pathname: '/users', search: '?status=active&q=Main', hash: '#content' }

test('panel links keep the page, filter and anchor when opening a dialog', () => {
  for (const to of [
    '/servers?server=2', '/servers?server=3&tab=proxies&port=3128', '/cascade?route=4', '/proxies?check=5',
    '/servers?new=1', '/subscriptions?user=13&new=1', '/users?new=1', '/proxies?new=1&kind=http', '/cascade?new=1',
  ]) {
    const destination = panelDestination(users, to)
    assert.deepEqual(destination.to, users)
    assert.equal(destination.options.state.panelDialog, to)
    assert.equal(destination.options.replace, false)
    assert.equal(destination.options.preventScrollReset, true)
  }
})

test('links inside a dialog replace it without adding extra Back steps', () => {
  const source = { ...users, state: { panelDialog: '/proxies?check=2' } }
  const next = panelDestination(source, '/servers?server=2&tab=logs')
  assert.deepEqual(next.to, users)
  assert.equal(next.options.replace, true)
  const dialog = dialogForLink(next.options.state.panelDialog)
  assert.equal(dialog.path, '/servers')
  assert.equal(dialog.params.get('tab'), 'logs')
})

test('section links and filtered lists still navigate normally', () => {
  for (const to of ['/', '/servers', '/settings#updates', '/cascade?issues=1', '/cascade?tab=links',
    '/users?status=blocked', '/subscriptions?user=13', '/proxies?server=2&port=3128', '/logs?server=2']) {
    assert.deepEqual(panelDestination(users, to), { to })
  }
})

test('direct links close to the matching section and retain independent filters', () => {
  for (const [pathname, search, expected] of [
    ['/users', '?status=active&q=Main&new=1', users.search],
    ['/servers', '?server=3&tab=proxies&port=3128', ''],
    ['/proxies', '?check=2&server=3&port=3128', '?server=3&port=3128'],
    ['/proxies', '?new=1&kind=socks5', ''],
    ['/subscriptions', '?new=1&user=13', '?user=13'],
    ['/cascade', '?route=2&issues=1&user=4', '?issues=1&user=4'],
  ]) {
    const direct = { pathname, search, hash: '#content' }
    assert.equal(panelDestination(direct, '/servers?server=1').options.replace, true)
    assert.deepEqual(withoutDialog(direct), { ...direct, search: expected })
  }
})

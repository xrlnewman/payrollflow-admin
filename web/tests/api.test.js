import test from 'node:test'
import assert from 'node:assert/strict'

import { createApiClient } from '../src/api.js'

function response(data, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() {
      return { code: 0, message: 'ok', data }
    },
  }
}

test('defaults to /api/v1 and adds an idempotency key to writes', async () => {
  const requests = []
  const client = createApiClient({
    fetchImpl: async (url, init) => {
      requests.push({ url, init })
      return response({ id: 'AP-1', status: '已确认' })
    },
  })

  const appointment = await client.checkinAppointment('AP-1')

  assert.equal(appointment.id, 'AP-1')
  assert.equal(requests[0].url, '/api/v1/appointments/AP-1/checkin')
  assert.equal(requests[0].init.method, 'POST')
  assert.match(requests[0].init.headers['Idempotency-Key'], /^cf-/)
})

test('uses a configured API origin without duplicating the API path', async () => {
  const requests = []
  const client = createApiClient({
    baseUrl: 'http://localhost:8080/api/v1/',
    fetchImpl: async (url) => {
      requests.push(url)
      return response({ list: [], total: 0 })
    },
  })

  await client.listAppointments({ page: 1, pageSize: 20 })

  assert.equal(requests[0], 'http://localhost:8080/api/v1/appointments?page=1&pageSize=20')
})

test('rejects non-zero API envelopes so callers can keep demo data', async () => {
  const client = createApiClient({
    fetchImpl: async () => ({
      ok: false,
      status: 409,
      async json() {
        return { code: 409, message: '状态不可推进', data: null }
      },
    }),
  })

  await assert.rejects(() => client.updateAppointmentStatus('AP-1', '候诊中'), /状态不可推进/)
})

test('薪资周期客户端覆盖计算、复核、发放与调整接口', async () => {
  const calls = []
  const client = createApiClient({ fetchImpl: async (url, init = {}) => { calls.push({ url, init }); return response({ id: 'PP-1', status: '待复核' }) } })
  await client.listPayrollPeriods({ keyword: '2026年7月', status: '待复核' })
  await client.getPayrollPeriod('PP-1')
  await client.calculatePayroll('PP-1')
  await client.reviewPayroll('PP-1')
  await client.addPayrollAdjustment('PP-1', { employeeId: 'EMP-1', amount: '120.35', reason: '夜班补贴' })
  await client.payPayroll('PP-1')
  assert.deepEqual(calls.map(({ url }) => url), ['/api/v1/payroll-periods?keyword=2026%E5%B9%B47%E6%9C%88&status=%E5%BE%85%E5%A4%8D%E6%A0%B8', '/api/v1/payroll-periods/PP-1', '/api/v1/payroll-periods/PP-1/calculate', '/api/v1/payroll-periods/PP-1/review', '/api/v1/payroll-periods/PP-1/adjustments', '/api/v1/payroll-periods/PP-1/pay'])
})

test('exposes mobile lifecycle and follow-up operations through the same client', async () => {
  const paths = []
  const client = createApiClient({
    fetchImpl: async (url) => {
      paths.push(url)
      return response({ id: 'ok' })
    },
  })

  await client.createAppointment({ patient: '演示客户', department: '全科门诊' })
  await client.checkinAppointment('AP-1')
  await client.updateAppointmentStatus('AP-1', '候诊中')
  await client.updateAppointmentStatus('AP-1', '处理中')
  await client.updateAppointmentStatus('AP-1', '已完成')
  await client.completeFollowup('FW-1')

  assert.deepEqual(paths, [
    '/api/v1/appointments',
    '/api/v1/appointments/AP-1/checkin',
    '/api/v1/appointments/AP-1/status',
    '/api/v1/appointments/AP-1/status',
    '/api/v1/appointments/AP-1/status',
    '/api/v1/followups/FW-1/complete',
  ])
})

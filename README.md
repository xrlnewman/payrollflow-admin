# PayrollFlow Admin

PayrollFlow 是薪酬绩效运营后台，覆盖员工档案、考勤汇总、绩效目标、薪资核算、复核发放和月度归档。人事专员处理核算，主管复核异常，员工查看个人结果。

## 薪资流程

1. 人事导入考勤与绩效结果，生成待核算薪资周期。
2. 系统按岗位、出勤、绩效和调整项计算明细，异常项进入复核队列。
3. 主管确认后生成发放批次，员工可查看个人薪资单与调整说明。
4. 周期关闭后归档明细、审批记录和审计事件，支持按月查询。
5. 所有写请求要求 `Idempotency-Key`，Redis 负责幂等结果和并发锁，MySQL 8.4 负责持久化。

```bash
# 一键启动 API + MySQL 8.4 + Redis 8（会自动加载合成演示数据）
docker compose -f deploy/docker-compose.yml up --build

# 或仅使用无外部依赖的内存模式运行 API
go run ./server

# 管理后台
cd web && npm install && npm run dev
```

前端默认请求 `/api/v1`，Vite 开发服务器会把 `/api` 和 `/healthz` 代理到 `http://localhost:8080`。部署到独立域名时，可在构建时设置 `VITE_API_BASE_URL=https://api.example.com`；客户端会自动补齐 `/api/v1`，所有创建、确认、状态推进和回访完成请求都会自动生成 `Idempotency-Key`。

后台的“薪资周期”“核算复核”“发放批次”“员工档案”按钮会优先调用真实 API；API 暂不可用时保留内置演示数据并提示当前数据来源。侧栏“移动端体验”提供员工与主管的窄屏视图，支持查看薪资单、确认调整项和提交反馈。

## API 示例

```bash
# 创建薪资单（重复发送相同 Idempotency-Key 只会创建一次）
curl -X POST http://localhost:8080/api/v1/appointments \
  -H 'Content-Type: application/json' -H 'Idempotency-Key: demo-create-001' \
  -d '{"patient":"演示客户","department":"全科门诊","doctor":"林负责人","scheduledAt":"2026-07-16T09:00:00+08:00"}'

# 推进状态：待确认 -> 已确认 -> 候诊中 -> 处理中 -> 已完成（将 AP-1001 替换为上一步返回的 id）
curl -X POST http://localhost:8080/api/v1/appointments/AP-1001/checkin -H 'Idempotency-Key: demo-checkin-001'
curl -X POST http://localhost:8080/api/v1/appointments/AP-1001/status \
  -H 'Content-Type: application/json' -H 'Idempotency-Key: demo-waiting-001' -d '{"status":"候诊中"}'

# 查看审计事件
curl http://localhost:8080/api/v1/appointments/AP-1001/events

# 完成回访
curl -X POST http://localhost:8080/api/v1/followups/FW-0716-001/complete -H 'Idempotency-Key: demo-followup-001'
```

演示数据均为虚构数据；项目不得用于真实医疗诊断、处方、支付或客户隐私存储。

## 运行范围

PayrollFlow 覆盖考勤、核算、复核、发放和归档的人事操作；所有演示数据均为虚构，不接入真实财务、人事或客户隐私。


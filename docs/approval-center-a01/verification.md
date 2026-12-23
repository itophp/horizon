# A01 离线样例复核

从项目根目录执行以下 PowerShell 代码块。使用项目当前锁文件安装的 Node.js 依赖，不访问网络、数据库或企微，不读取凭据。若锁文件或包布局变化，先核实 Ajv 和 YAML 的实际路径。此段是样例断言，不作为运行时的审批规则或权限实现。

**本地结果。** 两份输入通过 [Schema](contract.schema.json) 验证。按配置与身份样例重算两条路径、抄送和金额，与预期一致。检查发起人与回执、实例、附件、评论及同号租户对照。最后七个无效变体均被结构检查拒绝。没有执行真实企业的提单、下载、回调或跨租户鉴权。

```powershell
@'
const fs = require('node:fs')
const assert = require('node:assert/strict')
const Ajv = require('./node_modules/.pnpm/ajv@8.20.0/node_modules/ajv')
const yaml = require('./node_modules/.pnpm/yaml@2.9.1/node_modules/yaml')
const read = name => fs.readFileSync('docs/approval-center-a01/' + name, 'utf8')
const p = JSON.parse(read('purchase.json'))
const config = yaml.parse(read('connections.example.yaml'))
const schema = JSON.parse(read('contract.schema.json'))
const check = new Ajv().compile(schema)
for (const data of [config,p]) assert(check(data), JSON.stringify(check.errors))
const {tenant,accountId} = p.trustedContext
const design = p.publishInput.design
const dir = p.directory.find(d => d.tenant === tenant)
const conns = config.approval.connections
const [c] = conns.filter(x => x.tenant === tenant && x.organization_ids.includes(dir.organizationId))
assert.equal(c.key, p.binding.connectionKey)
assert.equal(c.revision, p.binding.configRevision)
assert.equal(c.key, p.correlation.connectionKey)
assert.equal(p.correlation.tenant, tenant)
assert(c.account_userids[accountId])
const {draft,submitInput:req,submitOutput:ack,expectedInstance:last} = p
const keys = design.fields.flatMap(f => [f.key,...(f.children||[]).map(k => f.key+'.'+k.key)])
assert.deepEqual(keys.sort(),Object.keys(p.binding.fieldIds).sort())
assert.equal(new Set(Object.values(p.binding.fieldIds)).size,keys.length)
for(const ref of [p.publishOutput,p.binding,draft,last]) {
  assert.equal(ref.templateCode,design.templateCode)
  assert.equal(ref.version,p.publishOutput.version)
}
assert.deepEqual(p.publishOutput.targets,[{organizationId:dir.organizationId,status:'active'}])
assert.equal(p.scenarios.length,2)
for(const {input,expected:e} of p.scenarios) {
  const id = input.departmentId
  assert(c.department_ids[id])
  assert(dir.memberships.some(x=>x.accountId===accountId && x.departmentId===id))
  assert.equal(input.draftId,draft.draftId)
  assert.equal(input.expectedRevision,draft.revision)
  const branches = design.branches.filter(b=>b.when.organizationId===dir.organizationId && b.when.departmentId===id)
  assert.equal(branches.length,1)
  const [b] = branches
  const dep = dir.departments.find(d=>d.id===id)
  const nodes = b.nodes.map(n=>{
    let ids
    switch(n.selector){
      case 'department_manager': ids=[dep.managerId]; break
      case 'parent_department_manager': ids=[dir.departments.find(d=>d.id===dep.parentId).managerId]; break
      case 'direct_supervisor': ids=[dir.reports.find(r=>r.accountId===accountId && r.departmentId===id).supervisorId]; break
      case 'iam_role': ids=dir.grants.filter(g=>g.roleId===n.roleId && g.status==='active').map(g=>g.accountId); break
      default: throw Error(n.selector)
    }
    assert(ids.length && ids.every(x=>c.account_userids[x]))
    return {mode:n.mode,accountIds:ids}
  })
  const ccAccountIds = b.cc.map(o=>o.accountId)
  assert(ccAccountIds.every(x=>c.account_userids[x]))
  const cents = draft.values.items.reduce((s,r)=>s+BigInt(r.quantity)*BigInt(r.unitPrice.replace('.','')),0n)
  const total = String(cents/100n)+'.'+String(cents%100n).padStart(2,'0')
  assert.deepEqual(e,{...input,previewId:e.previewId,templateCode:draft.templateCode,
    version:draft.version,branchId:b.id,nodes,ccAccountIds,total})
}
const chosen=p.scenarios.find(x=>x.expected.previewId===req.previewId).expected
assert.equal(req.draftId,chosen.draftId)
assert.equal(req.expectedRevision,chosen.expectedRevision)
assert.equal(last.applicantId,accountId)
assert.equal(last.departmentId,chosen.departmentId)
assert.equal(last.instanceId,ack.instanceId)
assert.equal(last.externalNo,ack.externalNo)
assert.equal(ack.externalNo,p.correlation.externalNo)
assert.deepEqual(last.values,draft.values)
assert.deepEqual(last.nodes.map(n=>({mode:n.mode,accountIds:n.participants.map(m=>m.accountId)})),chosen.nodes)
assert.deepEqual(last.ccAccountIds,chosen.ccAccountIds)
assert.equal(last.businessStatus,'approved')
assert.equal(last.channelStatus,2)
assert.equal(last.attachments.length,3)
assert.equal(new Set(last.attachments.map(a=>a.id)).size,3)
assert.equal(last.comments[0].id,last.attachments.find(a=>a.origin==='comment').sourceRef)
assert.equal(p.otherTenant.externalNo,last.externalNo)
assert.notEqual(p.otherTenant.tenant,tenant)
assert(conns.some(x=>x.key===p.otherTenant.connectionKey && x.tenant===p.otherTenant.tenant))
assert.equal(p.directory[1].departments[0].name,dir.departments[0].name)
for(const mutate of [
  x=>{x.submitInput.applicantId=401},
  x=>{x.submitInput.nodes=[]},
  x=>{x.submitInput.connectionKey='su-wecom'},
  x=>{x.submitOutput.externalNo=123},
  x=>{x.draft.values.items[0].unitPrice=6800},
  x=>{delete x.publishInput.design.branches[0].nodes[1].roleId},
  x=>{x.submitOutput.submissionStatus='unknown'}
]) {
  const copy=structuredClone(p)
  mutate(copy)
  assert.equal(check(copy),false)
}
console.log('A01 OK: 2 documents, 2 branches, 1 instance, 7 invalid inputs rejected')
'@ | node -
if ($LASTEXITCODE -ne 0) { throw "A01 fixture check failed" }
```

预期最后一行是 `A01 OK: 2 documents, 2 branches, 1 instance, 7 invalid inputs rejected`。七个反例涉及伪造申请人、审批节点、目标连接、数字单号、浮点单价、缺失角色标识，以及未知提交状态冒用成功单号。完整的授权负例和故障恢复测试仍按[开发计划](../approval-center-agent-development-plan.md)执行。

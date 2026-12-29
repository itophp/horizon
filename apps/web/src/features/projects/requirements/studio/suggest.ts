// Local Chinese business vocabulary for editable suggestions. No network or project writes.
export type DraftKind = "steps" | "objects" | "pages" | "fields";
type Context = {
  module: string;
  flow: string;
  story: string;
  node: string;
  object: string;
};
export type Suggestion = { name: string; description: string };
const clean = (value: unknown) => String(value ?? "").trim();
const trimIndex = (s: string) =>
  clean(s).replace(/^(?:[-*•]|[（(]?\d+[）).、．])\s*/, "");
const row = (name: string, description: string) => ({ name, description });
const split = (text: string) =>
  text
    .split(/[\r\n]+/)
    .map(trimIndex)
    .filter(Boolean);
function pairs(lines: string[]) {
  return lines
    .map((line) => {
      const [name, ...rest] = line.split("\t");
      return row(trimIndex(name), rest.map(clean).join(" "));
    })
    .filter((x) => x.name);
}

// 说明为可改写的建议，无条件、时限或权限时不补写这些规则。
const examples: [RegExp, string][] = [
  [
    /^(?:发起|申请)?(?:员工)?请假(?:流程|申请)?$/,
    "发起请假 > 处理请假申请 > 查看结果",
  ],
  [
    /^(?:访客申请|员工预约访客|访客预约)(?:流程)?$/,
    "员工申请 > 上级领导审批 > 发放访客链接和访客码 > 完成",
  ],
  [
    /^(?:临时访客提交自助申请|访客自助登记|自助登记)$/,
    "外部人员申请 > 接待人审批 > 接待人上级领导审批 > 完成",
  ],
  [
    /^(?:门岗确认到访并查看结果|到访核验)$/,
    "查看预约 > 核对并确认到访 > 展示本次确认结果",
  ],
  [
    /^(?:招聘需求|招聘流程)$/,
    "发起岗位招聘 > 招聘审批 > HR 接收需求 > 收集简历 > 发起面试 > 确认面试 > 发起 OFFER",
  ],
];
const actions: [RegExp, string][] = [
  [/发放.*(?:链接|访客码)|发码/, "将来访链接和访客码发给访客。"],
  [/查看预约/, "通过预约链接查看来访安排。"],
  [/确认到访|核验来访/, "对照预约信息核对访客，登记到访时间。"],
  [/展示.*确认结果/, "回显到访状态和本次确认时间。"],
  [/外部人员申请/, "填写访客资料和接待人联系方式。"],
  [/请假.*审批|审批.*请假|处理请假/, "查看请假时间和事由，记录处理结果。"],
  [/请假/, "填写请假起止时间和事由，提交申请。"],
  [/审批|审核/, "查看申请内容，记录处理结果。"],
  [/通知员工|查看结果/, "向员工展示本次申请的处理结果。"],
  [/HR 接收需求/, "核对岗位要求和目标人数。"],
  [/发起岗位招聘/, "提交招聘岗位和用人需求。"],
  [/简历/, "登记候选人资料及对应的招聘岗位。"],
  [/发起面试|面试邀约/, "发送面试时间与地点，请候选人确认。"],
  [/确认面试/, "记录候选人对面试安排的回复。"],
  [/offer/i, "向候选人发送录用通知。"],
  [/^完成$/, "结束本次流程。"],
];
function steps(text: string, ctx: Context) {
  const source = text || ctx.story || ctx.flow || "";
  const example = examples.find(([pattern]) => pattern.test(source));
  const chunks = (example?.[1] || source)
    .replace(
      /(?:请(?:帮我)?|帮我)?(?:生成|梳理|拆分)(?:以下)?(?:业务)?(?:流程|节点)[：:]?/g,
      "",
    )
    .split(
      /\r?\n|[-=]+>|[→⇒>＞；;。]|[，,]?(?:然后|接着|随后|最后)|[，,](?=[^，,、。]{0,8}(?:发起|提交|接收|申请|审批|审核|填写|核对|接待|通知|发放|登记|确认|查看|处理|完成|结束|录入|记录|发码|归档|发送|生成|通过|邀约|面试))|并(?=通知|发放|发送|确认|生成|记录|查看)/,
    )
    .map(trimIndex)
    .filter(Boolean);
  const items: Suggestion[] = [];
  for (const part of chunks) {
    const [, raw, detail] = /^([^：:]{1,24})[：:](.+)$/.exec(part) ||
      /^(.{2,14}?)(填写.+)$/.exec(part) || [null, part, ""];
    const name = raw
      .replace(/(?:通过)?后$/, "")
      .replace(/^(?:先由|再由|由|再|先)(?=.{2})/, "")
      .trim();
    if (!name) continue;
    if (/^(?:填写|录入|需要填写)/.test(name) && items.length) {
      items[items.length - 1].description = name;
      continue;
    }
    let description =
      clean(detail) || actions.find(([p]) => p.test(name))?.[1] || "";
    if (
      !detail &&
      /员工申请|预约访客|提交预约|访客申请/.test(name) &&
      /访客|来访/.test(source + ctx.flow + ctx.module)
    )
      description = "填写访客姓名、手机号码、身份证号码和来访事由。";
    if (!detail && /人事登记/.test(name) && /请假/.test(source + ctx.flow))
      description = "将请假时间和处理结果记入考勤记录。";
    if (raw.endsWith("通过后") && description)
      description = description.replace(/。$/, "") + "，通过后继续下一步。";
    if (!description) description = part;
    items.push(
      row(
        name.length > 18 ? name.slice(0, 17) + "…" : name,
        name.length > 18 ? part : description,
      ),
    );
  }
  return items;
}

// 对象是可复用的业务实体。员工、审批人、接待人等身份共用用户记录。
const objects: [RegExp, string, string, string][] = [
  [
    /访客|来访|门岗|核验|到访|外部人员|自助登记/,
    "访客",
    "记录来访人员的姓名和联系方式，可关联多次来访申请。",
    "访客姓名、手机号码、身份证号码",
  ],
  [
    /(?:访客|来访).{0,8}(?:预约|申请)|(?:预约|申请).{0,8}(?:访客|来访)|接待人|访客管理|自助登记/,
    "访客申请",
    "记录一次来访的事由、预计时间、接待人和处理结果。",
    "来访事由、预计来访时间、来访区域、接待人工号、审批结果",
  ],
  [
    /用户|员工|接待人|申请人|审批人|主管|上级|部门负责人|经办人|账号|帐号/,
    "用户",
    "统一记录人员身份和联系方式，可作为申请人、接待人或审批人。",
    "用户姓名、员工工号、手机号码、所属部门",
  ],
  [
    /请假|休假/,
    "请假申请",
    "记录请假人员、假别、起止时间和申请原因。",
    "请假类型、开始时间、结束时间、请假事由",
  ],
  [
    /面试|邀约|招聘/,
    "面试邀约",
    "记录候选人的面试安排与回复。",
    "候选人姓名、面试岗位、面试时间、面试地点",
  ],
  [
    /候选人|应聘者|应聘人|简历/,
    "候选人",
    "记录应聘人员的基本资料和联系方式，可关联多次面试邀约。",
    "候选人姓名、手机号码、面试岗位",
  ],
  [
    /打卡|考勤|补卡/,
    "打卡记录",
    "记录实际打卡人员、时间和地点。",
    "打卡时间、打卡地点",
  ],
  [
    /补卡/,
    "补卡申请",
    "记录需要补记的打卡时间、申请原因和处理结果。",
    "打卡时间、补卡原因、审批结果",
  ],
  [
    /审批记录|审批意见|审批时间|审批历史/,
    "审批记录",
    "记录每次审批的处理人、意见、时间和结果。",
    "审批人、审批意见、审批时间、审批结果",
  ],
];
function draftObjects(text: string, ctx: Context) {
  const context = [ctx.node, ctx.story, ctx.flow, ctx.module].join(" ");
  let source = text || context;
  // 简短描述可能只提到员工及填写动作，结合当前流程辨认申请类型。
  if (
    /^(?:员工|外部人员|访客)?(?:申请|预约|登记)(?:$|[，。\s])/.test(source) &&
    /访客|来访/.test(context)
  ) {
    source = "访客申请 " + source;
  }
  return objects
    .filter(([re]) => re.test(source))
    .map(([, name, description]) => row(name, description));
}
const fields: [RegExp, string, string][] = [
  [/用户姓名/, "用户姓名", "记录用户的姓名。"],
  [/员工工号/, "员工工号", "标识对应的员工。"],
  [/所属部门/, "所属部门", "记录用户所在部门。"],
  [/访客姓名|来访人姓名/, "访客姓名", "记录本次来访人员的姓名。"],
  [/(?<!接待人)手机(?:号码|号)?|联系电话|电话/, "手机号码", "用于联系本人。"],
  [/身份证(?:号码|号)?/, "身份证号码", "记录申请中填写的身份证号码。"],
  [/来访(?:事由|原因)|访问目的/, "来访事由", "说明本次来访的目的。"],
  [
    /(?:预约|预计|计划)?来访时间|预约时间/,
    "预计来访时间",
    "记录计划到达的日期和时间。",
  ],
  [/接待人工号/, "接待人工号", "标识本次负责接待的员工。"],
  [/接待人姓名/, "接待人姓名", "显示接待员工的姓名。"],
  [/接待人手机/, "接待人手机号码", "用于联系接待员工。"],
  [/来访区域/, "来访区域", "登记计划前往的区域。"],
  [/车牌/, "车牌号", "记录来访车辆的号牌。"],
  [/访客码/, "访客码", "记录本次预约对应的来访凭证。"],
  [/到访状态|来访状态/, "到访状态", "表示访客是否已到达。"],
  [/来访确认时间|到访时间/, "来访确认时间", "记录门岗确认访客到达的时间。"],
  [/请假类型|假别|假种/, "请假类型", "记录本次申请的假别。"],
  [/开始时间|开始日期|起止时间|起止日期/, "开始时间", "记录开始的日期和时间。"],
  [/结束时间|结束日期|起止时间|起止日期/, "结束时间", "记录结束的日期和时间。"],
  [/请假事由|请假原因/, "请假事由", "说明本次请假的原因。"],
  [/审批人/, "审批人", "记录处理此次申请的人员。"],
  [/审批意见/, "审批意见", "记录审批时填写的意见。"],
  [/审批结果/, "审批结果", "记录对申请作出的决定。"],
  [/审批时间/, "审批时间", "记录审批处理的时间。"],
  [/候选人姓名/, "候选人姓名", "标识收到邀约的候选人。"],
  [/面试时间/, "面试时间", "记录约定的面试日期和时间。"],
  [/面试地点/, "面试地点", "记录面试地点或线上会议入口。"],
  [/面试岗位/, "面试岗位", "标明本次面试对应的招聘岗位。"],
  [/打卡时间/, "打卡时间", "记录实际打卡时间。"],
  [/打卡地点|外勤地点/, "打卡地点", "记录打卡所在地点。"],
  [/补卡原因|补卡事由/, "补卡原因", "说明需要补卡的原因。"],
];
const patterns: [RegExp, string, string][] = [
  [
    /到访|门岗|核验/,
    "门岗访客列表|查看今日预约名单，核对来访信息并确认到访。\n到访详情|查看本次到访状态和确认时间。",
    "访客姓名、手机号码、访客码、到访状态、来访确认时间",
  ],
  [
    /审批|审核/,
    "审批列表|查看申请摘要，选择需要处理的记录。\n审批详情|核对申请内容，填写意见并提交审批结果。",
    "审批人、审批意见、审批结果、审批时间",
  ],
  [
    /请假|休假/,
    "请假申请|填写请假类型、起止时间和事由。\n我的请假|查看已提交的申请与处理进度。",
    "请假类型、开始时间、结束时间、请假事由",
  ],
  [
    /打卡|补卡|考勤/,
    "打卡记录|按日期查看打卡时间和地点。\n补卡申请|选择待补卡时间并说明原因。",
    "打卡时间、打卡地点、补卡原因",
  ],
  [
    /面试|邀约|招聘/,
    "面试邀约|填写岗位、时间和地点并发送邀约。\n邀约详情|查看面试安排并回复能否参加。",
    "候选人姓名、面试岗位、面试时间、面试地点",
  ],
  [
    /自助登记|临时访客|外部人员/,
    "访客申请（外部）|填写来访及接待人信息并提交。\n申请详情（外部）|查看申请结果与来访安排。",
    "访客姓名、手机号码、接待人工号、接待人手机号码、来访事由",
  ],
  [
    /访客码|来访凭证/,
    "访客凭证|查看本次预约的访客码和来访时间。",
    "访客姓名、访客码、预计来访时间",
  ],
  [
    /接待列表|接待详情/,
    "访客接待列表|查看本人接待的预约记录。\n访客详情|查看来访事由、时间和联系信息。",
    "访客姓名、手机号码、来访事由、预计来访时间",
  ],
  [
    /访客|来访/,
    "访客申请|填写访客姓名、手机号码、身份证号码、来访事由和预计来访时间。\n访客申请列表|查看提交的预约和处理进度。\n访客详情|查看来访安排与申请状态。",
    "访客姓名、手机号码、身份证号码、来访事由、预计来访时间",
  ],
];
function draftFields(
  text: string,
  match: [RegExp, string, string] | undefined,
  ctx: Context,
) {
  const object = clean(ctx.object).replace(/(?:信息|资料)$/, "");
  const entity = objects.find(([, name]) => name === object);
  const person = ["用户", "访客", "候选人"].includes(object)
    ? object
    : /访客|来访/.test([text, ctx.flow, ctx.module].join(" "))
      ? "访客"
      : "";
  const source = person
    ? text.replace(/(^|[、，,]|填写|录入)姓名/g, "$1" + person + "姓名")
    : text;
  const collect = (s: string) =>
    fields
      .filter(([re]) => re.test(s))
      .sort(([a], [b]) => s.search(a) - s.search(b))
      .map(([, name, desc]) => row(name, desc));
  if (entity && (!text || text === ctx.object || text.includes(entity[2])))
    return collect(entity[3]);
  const selected = collect(source);
  if (selected.length) return selected;
  if (
    /字段[为有：:]|填写|录入|包含|^[^，。,\n]+、[^，。,\n]+$/.test(text) &&
    /[,，、\n]/.test(text)
  ) {
    const names = text
      .replace(/^.*?(?:字段[为有：:]|填写|录入|包含)/, "")
      .split(/[、，,\n]/)
      .map(trimIndex)
      .filter(Boolean);
    if (names.length > 1 && names.every((n) => n.length < 10))
      return names.map((name) => row(name, ""));
  }
  if (entity) return collect(entity[3]);
  return match ? collect(match[2]) : [];
}
export const propose = (
  kind: DraftKind,
  input: string,
  ctx: Context,
): Suggestion[] => {
  const text = clean(input),
    lines = split(text);
  if (!["steps", "pages", "objects", "fields"].includes(kind)) return [];
  if (lines.some((l) => l.includes("\t"))) return pairs(lines);
  if (kind === "steps") return steps(text, ctx);
  if (kind === "objects") return draftObjects(text, ctx);
  const specific = patterns.find(([re]) => re.test(text));
  const request = /^([\u4e00-\u9fa5]{2,8})申请(?:流程)?$/.exec(text);
  if (
    !specific &&
    request &&
    !/^(员工|提交|发起|我的|内部|外部)$/.test(request[1])
  ) {
    return kind === "pages"
      ? [
          row(request[1] + "申请", "填写" + request[1] + "事由并提交申请。"),
          row(
            request[1] + "申请列表",
            "查看已提交的" + request[1] + "申请及处理进度。",
          ),
        ]
      : [
          row("申请人", "发起" + request[1] + "申请的员工。"),
          row("申请事由", "说明申请" + request[1] + "的原因。"),
        ];
  }
  const match =
    specific ||
    [ctx.node, ctx.story, ctx.flow, ctx.module]
      .map((s) => patterns.find(([re]) => re.test(s)))
      .find(Boolean);
  if (kind === "pages")
    return match
      ? match[1].split("\n").map((s) => {
          const [name, description] = s.split("|");
          return row(
            name,
            description.replace(/^([^，]+)，(.+)$/, "**$1**，$2"),
          );
        })
      : [];
  return draftFields(text, match, ctx);
};

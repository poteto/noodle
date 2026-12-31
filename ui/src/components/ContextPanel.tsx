import { labelText, useLocale, statusText } from "~/i18n";
import {
  useActiveChannel,
  useSuspenseSnapshot,
  useReviewDiff,
  formatCost,
  formatDuration,
} from "~/client";
import type { Snapshot, Session, Order, PendingReviewItem } from "~/client";
import { MetricCard } from "./MetricCard";
import { StageRail } from "./StageRail";
import { DiffViewer } from "./DiffViewer";

function keyByOccurrence(values: string[]): { key: string; value: string }[] {
  const counts = new Map<string, number>();
  return values.map((value) => {
    const next = (counts.get(value) ?? 0) + 1;
    counts.set(value, next);
    return { key: `${value}:${next}`, value };
  });
}

function contextFillColor(cwPct: number): string {
  if (cwPct > 80) {
    return "var(--color-red)";
  }
  if (cwPct > 50) {
    return "var(--color-accent)";
  }
  return "var(--color-green)";
}

function findOrderForSession(sessionId: string, snapshot: Snapshot): Order | undefined {
  return snapshot.orders.find((order) =>
    order.stages.some((stage) => stage.session_id === sessionId),
  );
}

function SystemFooter({ snapshot }: { snapshot: Snapshot }) {
  const { t } = useLocale();
  return (
    <div className="context-footer">
      <div className="context-footer-grid">
        <div>
          <div className="context-footer-label">{t("loop")}</div>
          <div className="context-footer-value">{statusText(t, snapshot.loop_state)}</div>
        </div>
        <div>
          <div className="context-footer-label">{t("active")}</div>
          <div className="context-footer-value">{snapshot.active.length}</div>
        </div>
        <div>
          <div className="context-footer-label">{t("orders")}</div>
          <div className="context-footer-value">{snapshot.orders.length}</div>
        </div>
        <div>
          <div className="context-footer-label">{t("cost")}</div>
          <div className="context-footer-value">{formatCost(snapshot.total_cost_usd)}</div>
        </div>
      </div>
    </div>
  );
}

function SchedulerContext({ snapshot }: { snapshot: Snapshot }) {
  const { t } = useLocale();
  const warningCount = snapshot.warnings?.length ?? 0;
  const warningsWithKeys = keyByOccurrence(snapshot.warnings ?? []);
  const completedOrders = snapshot.orders.filter((o) => o.status === "completed").length;

  return (
    <>
      <div className="context-header">{t("systemStatus")}</div>

      <div className="metric-grid">
        <MetricCard label={t("loop")} value={statusText(t, snapshot.loop_state)} />
        <MetricCard label={t("active")} value={String(snapshot.active.length)} />
        <MetricCard label={t("orders")} value={String(snapshot.orders.length)} />
        <MetricCard label={t("cost")} value={formatCost(snapshot.total_cost_usd)} />
      </div>

      {snapshot.active.length > 0 && (
        <>
          <div className="ctx-section-label">{t("activeAgents")}</div>
          <div className="stage-rail">
            {snapshot.active.map((s) => {
              const isRunning = s.status === "running";
              return (
                <div key={s.id} className={`stage-item ${isRunning ? "current" : ""}`}>
                  <div className={`stage-dot ${isRunning ? "active" : "pending"}`} />
                  <span>{s.display_name || s.id}</span>
                </div>
              );
            })}
          </div>
        </>
      )}

      {snapshot.orders.length > 0 && (
        <>
          <div className="ctx-section-label">{t("pipeline")}</div>
          <div className="ctx-progress">
            <div className="ctx-progress-label">
              <span>
                {completedOrders}/{snapshot.orders.length} {t("ordersUnit")}
              </span>
            </div>
            <div className="ctx-progress-bar">
              <div
                className="ctx-progress-fill"
                style={{
                  width: `${snapshot.orders.length > 0 ? (completedOrders / snapshot.orders.length) * 100 : 0}%`,
                  background: "var(--color-green)",
                }}
              />
            </div>
          </div>
        </>
      )}

      {warningCount > 0 && (
        <>
          <div className="ctx-section-label">{t("warnings")}</div>
          <div style={{ padding: "0 16px" }}>
            <div className="file-list">
              {warningsWithKeys.map((warning) => (
                <div
                  key={warning.key}
                  className="file-item"
                  style={{ color: "var(--color-red)", lineHeight: 1.8 }}
                >
                  {warning.value}
                </div>
              ))}
            </div>
          </div>
        </>
      )}
    </>
  );
}

function AgentContext({ session, snapshot }: { session: Session; snapshot: Snapshot }) {
  const { t } = useLocale();
  const order = findOrderForSession(session.id, snapshot);

  const completedStages = order ? order.stages.filter((s) => s.status === "completed").length : 0;
  const totalStages = order ? order.stages.length : 0;
  const progressPct = totalStages > 0 ? (completedStages / totalStages) * 100 : 0;
  const cwPct = Math.round(session.context_window_usage_pct);
  const worktreeName = session.worktree_name?.trim() || "Not available";

  return (
    <>
      <div className="context-header">{session.display_name || session.id}</div>

      <div className="metric-grid">
        <MetricCard label={t("cost")} value={formatCost(session.total_cost_usd)} />
        <MetricCard label={t("durationLabel")} value={formatDuration(session.duration_seconds)} />
        <MetricCard label={t("context")} value={`${cwPct}%`} />
        <MetricCard label={t("model")} value={session.model} />
      </div>

      <div className="ctx-inline-stat">
        <span className="ctx-inline-stat-label">{t("worktree")}</span>
        <span className="ctx-inline-stat-value" title={worktreeName}>
          {worktreeName}
        </span>
      </div>

      {/* Context window bar */}
      <div className="ctx-progress">
        <div className="ctx-progress-bar">
          <div
            className="ctx-progress-fill"
            style={{
              width: `${Math.min(cwPct, 100)}%`,
              background: contextFillColor(cwPct),
            }}
          />
        </div>
        <div className="ctx-progress-label">
          <span>
            {cwPct}% {t("contextUsed")}
          </span>
        </div>
      </div>

      {/* Stage pipeline */}
      {order && (
        <>
          <div className="ctx-section-label">{t("pipeline")}</div>
          <StageRail stages={order.stages} />

          {totalStages > 0 && (
            <div className="ctx-progress" style={{ marginTop: 12 }}>
              <div className="ctx-progress-bar">
                <div
                  className="ctx-progress-fill"
                  style={{ width: `${progressPct}%`, background: "var(--color-green)" }}
                />
              </div>
              <div className="ctx-progress-label">
                <span>
                  {completedStages}/{totalStages} {labelText(t, "stages")}
                </span>
              </div>
            </div>
          )}
        </>
      )}
    </>
  );
}

function ReviewDiffPanel({ review }: { review: PendingReviewItem }) {
  const { t } = useLocale();
  const { data, isLoading, error } = useReviewDiff(review.order_id);

  return (
    <>
      <div className="context-header">{t("reviewDiff")}</div>
      <DiffViewer
        diff={data?.diff ?? ""}
        stat={data?.stat ?? ""}
        isLoading={isLoading}
        error={error?.message}
      />
    </>
  );
}

export function ContextPanel() {
  const { t } = useLocale();
  const { activeChannel } = useActiveChannel();
  const { data: snapshot } = useSuspenseSnapshot();

  const session =
    activeChannel.type === "agent"
      ? snapshot.sessions.find((s) => s.id === activeChannel.sessionId)
      : undefined;

  const pendingReview =
    activeChannel.type === "agent"
      ? snapshot.pending_reviews?.find((r) => r.session_id === activeChannel.sessionId)
      : undefined;

  let content = (
    <>
      <div className="context-header">{t("agent")}</div>
      <div className="context-body">
        <span
          style={{
            fontFamily: "var(--font-mono)",
            fontSize: 12,
            color: "var(--color-text-tertiary)",
          }}
        >
          {t("sessionNotFound")}
        </span>
      </div>
    </>
  );

  if (activeChannel.type === "scheduler") {
    content = <SchedulerContext snapshot={snapshot} />;
  } else if (pendingReview) {
    content = <ReviewDiffPanel review={pendingReview} />;
  } else if (session) {
    content = <AgentContext session={session} snapshot={snapshot} />;
  }

  return (
    <aside className="context-panel">
      <div style={{ flex: 1, overflowY: "auto" }}>{content}</div>
      <SystemFooter snapshot={snapshot} />
    </aside>
  );
}

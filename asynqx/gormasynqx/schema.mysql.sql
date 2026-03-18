-- asynqx/gormasynqx 默认任务状态表（MySQL）
-- 状态流转：CREATED -> QUEUED -> RUNNING -> SUCCESS|FAILED

CREATE TABLE `asynqx_tasks` (
  `id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `biz_id` VARCHAR(64) NOT NULL COMMENT '业务侧唯一标识（建议唯一索引）',
  `task_id` VARCHAR(64) DEFAULT NULL COMMENT 'asynq 任务 ID，入队成功后写入',
  `task_type` VARCHAR(128) NOT NULL,
  `queue_name` VARCHAR(64) NOT NULL DEFAULT 'default',
  `status` VARCHAR(16) NOT NULL COMMENT 'CREATED/QUEUED/RUNNING/SUCCESS/FAILED',
  `last_error` TEXT,
  `created_at` DATETIME(3) NOT NULL,
  `queued_at` DATETIME(3) DEFAULT NULL,
  `running_at` DATETIME(3) DEFAULT NULL,
  `last_failed_at` DATETIME(3) DEFAULT NULL,
  `finished_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_asynqx_tasks_biz_id` (`biz_id`),
  UNIQUE KEY `uk_asynqx_tasks_task_id` (`task_id`),
  KEY `idx_asynqx_tasks_type_status` (`task_type`),
  KEY `idx_asynqx_tasks_queue_status` (`queue_name`),
  KEY `idx_asynqx_tasks_status_created_at` (`status`, `created_at`),
  KEY `idx_asynqx_tasks_status_updated_at` (`status`, `updated_at`),
  CONSTRAINT `chk_asynqx_tasks_status`
    CHECK (`status` IN ('CREATED', 'QUEUED', 'RUNNING', 'SUCCESS', 'FAILED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

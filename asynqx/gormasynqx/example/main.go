package main

import (
	"context"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/asynqx"
	"gitlab.fx696.com/trade/kit/asynqx/gormasynqx"
	"gitlab.fx696.com/trade/kit/gormx"
	"gorm.io/gorm"
)

type orderPayload struct {
	OrderID int64 `json:"order_id"`
}

func main() {
	// 1) 初始化 DB（建议用 gormx.Open）
	db, err := gormx.Open(
		gormx.MySQL,
		"user:pass@tcp(127.0.0.1:3306)/demo?charset=utf8mb4&parseTime=True&loc=Local",
	)
	if err != nil {
		panic(err)
	}

	// 2) 迁移默认任务状态表
	if err := gormasynqx.AutoMigrate(db); err != nil {
		panic(err)
	}
	store, err := gormasynqx.NewStore(db)
	if err != nil {
		panic(err)
	}

	// 3) 初始化 asynqx（注入状态存储）
	redisOpt := asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}
	client, err := asynqx.NewClient(
		asynqx.WithClientRedisConnOpt(redisOpt),
		asynqx.WithClientTaskStateStore(store),
	)
	if err != nil {
		panic(err)
	}
	defer client.Close()

	handler := asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	})
	_, err = asynqx.NewServer(
		asynqx.WithServerRedisConnOpt(redisOpt),
		asynqx.WithServerHandler(handler),
		asynqx.WithServerTaskStateStore(store),
	)
	if err != nil {
		panic(err)
	}

	// 4) 在业务事务中插入 CREATED（与主业务数据同事务）
	bizID := "order-1001:create"
	if err := db.Transaction(func(tx *gorm.DB) error {
		// TODO: 这里同时写入你的主业务表（订单、流水等）
		return tx.Create(&gormasynqx.TaskRecord{
			BizID:     bizID,
			TaskType:  "order:create",
			QueueName: "critical",
			Status:    string(asynqx.TaskStateCreated),
		}).Error
	}); err != nil {
		panic(err)
	}

	// 5) 投递任务（带 TaskRef 关联 CREATED 记录），成功后状态会推进到 QUEUED
	ctx := asynqx.WithTaskRef(context.Background(), asynqx.TaskRef{BizID: bizID})
	if _, err := client.Enqueue(
		ctx,
		"order:create",
		orderPayload{OrderID: 1001},
		asynq.Queue("critical"),
		asynq.MaxRetry(10),
	); err != nil {
		panic(err)
	}

	// 6) Outbox 风格补投递示意：
	// 定时扫描创建超过阈值但仍是 CREATED 的记录，重新 Enqueue。
	// db.Where("status = ? AND created_at < ?", asynqx.TaskStateCreated, time.Now().Add(-2*time.Minute)).Find(&rows)
	_ = time.Minute
}

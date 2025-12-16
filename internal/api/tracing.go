package api

import (
	"fmt"
	"github.com/DataDog/dd-trace-go/v2/ddtrace/tracer"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func traceHTTP() gin.HandlerFunc {
	return func(c *gin.Context) {
		route := c.FullPath()
		if route == "/healthz" || route == "/readyz" || route == "/metrics" {
			c.Next()
			return
		}
		if route == "" {
			route = "unmatched"
		}
		span, ctx := tracer.StartSpanFromContext(c.Request.Context(), "http.request", tracer.ResourceName(c.Request.Method+" "+route), tracer.SpanType("web"))
		c.Request = c.Request.WithContext(ctx)
		defer span.Finish()
		c.Next()
		span.SetTag("http.status_code", c.Writer.Status())
		if c.Writer.Status() >= 500 {
			span.SetTag("error", true)
		}
	}
}

// InstrumentDB records operation duration without exporting SQL literals or financial data.
func InstrumentDB(db *gorm.DB) error {
	before := func(tx *gorm.DB) {
		span, ctx := tracer.StartSpanFromContext(tx.Statement.Context, "postgres.query", tracer.SpanType("sql"), tracer.ResourceName(tx.Statement.Table))
		tx.Statement.Context = ctx
		tx.InstanceSet("financex.span", span)
	}
	after := func(tx *gorm.DB) {
		if v, ok := tx.InstanceGet("financex.span"); ok {
			if span, ok := v.(*tracer.Span); ok {
				span.SetTag("db.system", "postgresql")
				if tx.Error != nil && tx.Error != gorm.ErrRecordNotFound {
					span.SetTag("error", true)
				}
				span.Finish()
			}
		}
	}
	for name, register := range map[string]func() error{
		"query": func() error {
			if err := db.Callback().Query().Before("gorm:query").Register("financex:before", before); err != nil {
				return err
			}
			return db.Callback().Query().After("gorm:after_query").Register("financex:after", after)
		},
		"create": func() error {
			if err := db.Callback().Create().Before("gorm:create").Register("financex:before", before); err != nil {
				return err
			}
			return db.Callback().Create().After("gorm:create").Register("financex:after", after)
		},
		"update": func() error {
			if err := db.Callback().Update().Before("gorm:update").Register("financex:before", before); err != nil {
				return err
			}
			return db.Callback().Update().After("gorm:update").Register("financex:after", after)
		},
		"delete": func() error {
			if err := db.Callback().Delete().Before("gorm:delete").Register("financex:before", before); err != nil {
				return err
			}
			return db.Callback().Delete().After("gorm:delete").Register("financex:after", after)
		},
		"raw": func() error {
			if err := db.Callback().Raw().Before("gorm:raw").Register("financex:before", before); err != nil {
				return err
			}
			return db.Callback().Raw().After("gorm:raw").Register("financex:after", after)
		},
		"row": func() error {
			if err := db.Callback().Row().Before("gorm:row").Register("financex:before", before); err != nil {
				return err
			}
			return db.Callback().Row().After("gorm:row").Register("financex:after", after)
		},
	} {
		if err := register(); err != nil {
			return fmt.Errorf("trace %s: %w", name, err)
		}
	}
	return nil
}

package api

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// Both branches match a partial covering index. Windows operate on monthly aggregates,
// rather than sorting all raw records. Date bounds remain sargable.
const reportSQL = `WITH daily AS (
 SELECT date,category_id,'INCOME'::text AS type,sum(amount) AS amount FROM transactions
 WHERE user_id=? AND date>=? AND date<? AND type='INCOME' GROUP BY date,category_id
 UNION ALL
 SELECT date,category_id,'EXPENSE'::text AS type,sum(amount) AS amount FROM transactions
 WHERE user_id=? AND date>=? AND date<? AND type='EXPENSE' GROUP BY date,category_id
), grouped AS (
 SELECT to_char(date,'YYYY-MM') AS period, category_id,type,sum(amount) AS amount
 FROM daily GROUP BY 1,2,3
), periods AS (
 SELECT period, sum(CASE WHEN type='INCOME' THEN amount ELSE -amount END) AS net FROM grouped GROUP BY period
), running AS (
 SELECT period,sum(net) OVER(ORDER BY period ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) AS running_net FROM periods
)
SELECT g.period,c.name AS category,g.type,g.amount,r.running_net
FROM grouped g JOIN categories c ON c.id=g.category_id JOIN running r USING(period)
ORDER BY g.period,c.name,g.type`

type reportRow struct {
	Period     string          `json:"period"`
	Category   string          `json:"category"`
	Type       string          `json:"type"`
	Amount     decimal.Decimal `json:"amount"`
	RunningNet decimal.Decimal `json:"runningNet"`
}

func (s *Server) report(c *gin.Context) {
	year, err := strconv.Atoi(c.Param("year"))
	if err != nil || year < 1900 || year > 9998 {
		fail(c, 400, "year must be between 1900 and 9998")
		return
	}
	month := 0
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(1, 0, 0)
	if c.Param("month") != "" {
		month, err = strconv.Atoi(c.Param("month"))
		if err != nil || month < 1 || month > 12 {
			fail(c, 400, "month must be between 1 and 12")
			return
		}
		start = time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		end = start.AddDate(0, 1, 0)
	}
	rows := []reportRow{}
	lo, hi := start.Format("2006-01-02"), end.Format("2006-01-02")
	if err = s.db(c).Raw(reportSQL, owner(c), lo, hi, owner(c), lo, hi).Scan(&rows).Error; err != nil {
		dbError(c, err)
		return
	}
	income, expense := map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	ti, te := decimal.Zero, decimal.Zero
	for _, r := range rows {
		if r.Type == "INCOME" {
			income[r.Category] = income[r.Category].Add(r.Amount)
			ti = ti.Add(r.Amount)
		} else {
			expense[r.Category] = expense[r.Category].Add(r.Amount)
			te = te.Add(r.Amount)
		}
	}
	result := gin.H{"year": year, "totalIncome": income, "totalExpense": expense, "incomeAmount": ti, "expenseAmount": te, "netSaving": ti.Sub(te), "breakdown": rows}
	if month != 0 {
		result["month"] = month
	}
	c.JSON(200, result)
}

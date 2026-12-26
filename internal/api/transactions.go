package api

import (
	"encoding/base64"
	"encoding/json"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type cursor struct {
	Date string `json:"date"`
	ID   int64  `json:"id"`
}

func validMoney(d decimal.Decimal) bool {
	return d.IsPositive() && d.Equal(d.Round(2)) && d.LessThan(decimal.New(1, 16))
}
func (s *Server) saveTransaction(c *gin.Context) {
	var in struct {
		Amount      moneyInput `json:"amount"`
		Date        string     `json:"date"`
		Category    string     `json:"category"`
		Description string     `json:"description"`
	}
	if !bind(c, &in) {
		return
	}
	date, err := dateOnly(in.Date)
	if err != nil || date > today() || !validMoney(in.Amount.Decimal) || len(in.Description) > 500 {
		fail(c, 400, "positive amount with at most two decimals, date not in future, and description up to 500 bytes required")
		return
	}
	var cat Category
	if err = s.db(c).Where("lower(name)=lower(?) AND (user_id=? OR user_id IS NULL)", clean(in.Category), owner(c)).Take(&cat).Error; err != nil {
		dbError(c, err)
		return
	}
	row := Transaction{UserID: owner(c), CategoryID: cat.ID, Type: cat.Type, Amount: in.Amount.Decimal, Date: date, Description: in.Description}
	if c.Request.Method == "PUT" {
		id, ok := pathID(c)
		if !ok {
			return
		}
		row.ID = id
		result := s.db(c).Model(&Transaction{}).Where("id=? AND user_id=?", id, owner(c)).Updates(map[string]any{"amount": row.Amount, "date": row.Date, "description": row.Description, "category_id": row.CategoryID, "type": row.Type})
		if result.Error != nil {
			dbError(c, result.Error)
			return
		}
		if result.RowsAffected == 0 {
			fail(c, 404, "transaction not found")
			return
		}
		c.JSON(200, row)
		return
	}
	if err = s.db(c).Create(&row).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(201, row)
}
func (s *Server) transactions(c *gin.Context) {
	limit, ok := pageLimit(c)
	if !ok {
		return
	}
	q := s.db(c).Model(&Transaction{}).Select("id,user_id,category_id,type,amount,to_char(date,'YYYY-MM-DD') AS date,description").Where("user_id=?", owner(c))
	start, end := c.Query("startDate"), c.Query("endDate")
	for _, v := range []string{start, end} {
		if v != "" {
			if _, err := dateOnly(v); err != nil {
				fail(c, 400, "dates must use YYYY-MM-DD")
				return
			}
		}
	}
	if start != "" && end != "" && start > end {
		fail(c, 400, "startDate must not exceed endDate")
		return
	}
	if start != "" {
		q = q.Where("date>=?", start)
	}
	if end != "" {
		q = q.Where("date<=?", end)
	}
	if t := c.Query("type"); t != "" {
		if !validType(t) {
			fail(c, 400, "invalid type")
			return
		}
		q = q.Where("type=?", t)
	}
	if name := c.Query("category"); name != "" {
		q = q.Where("category_id IN (SELECT id FROM categories WHERE lower(name)=lower(?) AND (user_id=? OR user_id IS NULL))", name, owner(c))
	}
	if v := c.Query("cursor"); v != "" {
		var cur cursor
		raw, err := base64.RawURLEncoding.DecodeString(v)
		if err != nil || json.Unmarshal(raw, &cur) != nil || cur.ID < 1 {
			fail(c, 400, "invalid cursor")
			return
		}
		if _, err = dateOnly(cur.Date); err != nil {
			fail(c, 400, "invalid cursor date")
			return
		}
		q = q.Where("(date,id)<(?,?)", cur.Date, cur.ID)
	}
	rows := []Transaction{}
	// Qualify the date: an unqualified ORDER BY date would sort the formatted
	// projection and prevent PostgreSQL from using the date index ordering.
	if err := q.Order("transactions.date DESC,transactions.id DESC").Limit(limit + 1).Find(&rows).Error; err != nil {
		dbError(c, err)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		raw, _ := json.Marshal(cursor{last.Date, last.ID})
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	c.JSON(200, gin.H{"items": rows, "nextCursor": next, "limit": limit})
}
func (s *Server) deleteTransaction(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	result := s.db(c).Where("id=? AND user_id=?", id, owner(c)).Delete(&Transaction{})
	if result.Error != nil {
		dbError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		fail(c, 404, "transaction "+strconv.FormatInt(id, 10)+" not found")
		return
	}
	c.Status(204)
}
func (s *Server) getTransaction(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var transaction Transaction
	err := s.db(c).
		Select("id, category_id, type, amount, to_char(date, 'YYYY-MM-DD') AS date, description").
		Where("id = ? AND user_id = ?", id, owner(c)).
		Take(&transaction).
		Error
	if err != nil {
		dbError(c, err)
		return
	}
	c.JSON(200, transaction)
}

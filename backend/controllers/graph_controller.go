package controllers

import (
	"context"
	"fmt"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterGraphOperations adds the network graph operation to a, the authenticated API.
func RegisterGraphOperations(a huma.API) {
	api.Register(a, huma.Operation{
		OperationID: "get-graph", Method: http.MethodGet, Path: "/graph",
		Summary: "Get the network of contacts, their relationships and shared activities", Tags: []string{"graph"},
		Description: "Every contact that is not archived is a node. A relationship between two contacts is an edge. " +
			"An activity with two or more contacts is a node with an edge to each of them.",
	}, getGraph)
}

// GraphNode is a contact or an activity in the network.
type GraphNode struct {
	ID             string   `json:"id" doc:"c-{contact id} or a-{activity id}"`
	Type           string   `json:"type" enum:"contact,activity"`
	Label          string   `json:"label" doc:"The contact's name or the activity's title"`
	PhotoThumbnail string   `json:"photo_thumbnail,omitempty" doc:"Address of the contact's thumbnail"`
	Circles        []string `json:"circles,omitempty" nullable:"false" doc:"The contact's circles"`
}

// GraphEdge joins two nodes of the network.
type GraphEdge struct {
	ID        string `json:"id"`
	Source    string `json:"source" doc:"A node's id"`
	Target    string `json:"target" doc:"A node's id"`
	Type      string `json:"type" enum:"relationship,activity"`
	Label     string `json:"label" doc:"The relationship's type or the activity's title"`
	EndDate   string `json:"end_date,omitempty" doc:"When the relationship ended: YYYY, YYYY-MM or YYYY-MM-DD"`
	StartDate string `json:"start_date,omitempty" doc:"When the relationship began or will begin, in the same form"`
}

// Graph is the network of the user's contacts.
type Graph struct {
	Nodes []GraphNode `json:"nodes" nullable:"false"`
	Edges []GraphEdge `json:"edges" nullable:"false"`
}

func getGraph(ctx context.Context, _ *struct{}) (*out[Graph], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	db, userID := r.db, r.userID

	// 1. Fetch all contacts (minimal fields for performance), excluding archived
	var contacts []models.Contact
	if err := db.Select("id", "firstname", "lastname", "photo_thumbnail_file", "circles").
		Where("user_id = ? AND archived = ?", userID, false).
		Find(&contacts).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to fetch contacts").WithError(err)
	}

	// 2. Fetch all relationships where related_contact_id is set (linked relationships)
	var relationships []models.Relationship
	if err := db.Where("user_id = ? AND related_contact_id IS NOT NULL", userID).
		Find(&relationships).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to fetch relationships").WithError(err)
	}

	// 3. Fetch all activities with their contacts
	var activities []models.Activity
	if err := db.Preload("Contacts", func(db *gorm.DB) *gorm.DB {
		return db.Select("id").Where("user_id = ?", userID)
	}).Where("user_id = ?", userID).Find(&activities).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to fetch activities").WithError(err)
	}

	// Build nodes array
	nodes := make([]GraphNode, 0, len(contacts)+len(activities))

	// Add contact nodes
	for _, contact := range contacts {
		label := strings.TrimSpace(contact.Firstname + " " + contact.Lastname)
		if label == "" {
			label = "Unknown"
		}
		nodes = append(nodes, GraphNode{
			ID:             fmt.Sprintf("c-%d", contact.ID),
			Type:           "contact",
			Label:          label,
			PhotoThumbnail: models.ThumbnailURL(contact.ID, contact.PhotoThumbnailFile),
			Circles:        contact.Circles,
		})
	}

	// Add activity nodes (only for activities with 2+ contacts)
	activityNodeIDs := make(map[uint]bool)
	for _, activity := range activities {
		if len(activity.Contacts) >= 2 {
			nodes = append(nodes, GraphNode{
				ID:    fmt.Sprintf("a-%d", activity.ID),
				Type:  "activity",
				Label: activity.Title,
			})
			activityNodeIDs[activity.ID] = true
		}
	}

	// Build edges array
	edges := make([]GraphEdge, 0)

	// Add relationship edges (contact -> contact)
	for _, rel := range relationships {
		if rel.RelatedContactID != nil {
			edges = append(edges, GraphEdge{
				ID:        fmt.Sprintf("r-%d", rel.ID),
				Source:    fmt.Sprintf("c-%d", rel.ContactID),
				Target:    fmt.Sprintf("c-%d", *rel.RelatedContactID),
				Type:      "relationship",
				Label:     rel.Type,
				EndDate:   rel.EndDate,
				StartDate: rel.StartDate,
			})
		}
	}

	// Add activity edges (star pattern: activity node -> each participating contact)
	for _, activity := range activities {
		if activityNodeIDs[activity.ID] {
			activityNodeID := fmt.Sprintf("a-%d", activity.ID)
			for _, contact := range activity.Contacts {
				edges = append(edges, GraphEdge{
					ID:     fmt.Sprintf("ae-%d-%d", activity.ID, contact.ID),
					Source: activityNodeID,
					Target: fmt.Sprintf("c-%d", contact.ID),
					Type:   "activity",
					Label:  activity.Title,
				})
			}
		}
	}

	return respond(Graph{Nodes: nodes, Edges: edges}), nil
}

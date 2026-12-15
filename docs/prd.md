# Product Requirements Document

## Overview

Create an MCP server for efficient retrieval of POE2-related information to help models provide up-to-date, accurate information in POE2 contexts.

## Background

Complicated relationships and broad item pools cause confusion for humans and AI models tasked with understanding more about POE2, creating their own builds, or experimenting with new concepts.

## Problem

The [poe2DB](https://poe2db.tw/) is data-rich but is not ideal for models and agents trying to efficiently retrieve data from the database. All pages are full featured HTML meant for browser parsing.

## Goals

- Provide pre-parsing functionality for agents to retrieve token-efficient outputs when querying about a game mechanic, item, or other concept.
- Provide a searchable index capability enabling the models to search and learn freely about an item or concept as needed.

## Non-Goals

- Create our own dataset for POE2.


# frozen_string_literal: true

# Tests for the parts of the SketchUp builder that do not need SketchUp.
#
# The geometry helpers here are deliberate duplicates of the Go implementation
# in internal/geom, internal/spec and internal/model. These tests pin the two
# together: the expected values are the same ones asserted on the Go side, so if
# the implementations drift apart, this fails.
#
#   ruby sketchup/vito_builder_test.rb

require 'minitest/autorun'
require_relative 'vito_builder'

class VitoBuilderTest < Minitest::Test
  def setup
    @spec = Vito.load_spec(Vito::SPEC_PATH)
  end

  def test_spec_loads
    assert_equal 'L2', @spec.dig('meta', 'length_variant')
    assert_equal 'mm', @spec.dig('meta', 'units')
    assert_operator @spec.dig('meta', 'spec_version'), :>=, 2
  end

  def test_dim_reads_value_nodes
    assert_in_delta 3200.0, Vito.dim(@spec, %w[exterior wheelbase]), 1e-9
    assert_in_delta 1270.0, Vito.dim(@spec, %w[interior width_between_arches]), 1e-9
  end

  # Mirrors TestBuildSpaceReflectsTheMeasuredRowTwo in internal/spec.
  def test_build_length_matches_go
    rear_x = Vito.dim(@spec, %w[interior rear_inner_x])
    row2 = Vito.dim(@spec, %w[seating row2 x_rear])
    assert_in_delta 1627.0, rear_x - row2, 2.0
  end

  # Mirrors TestRowTwoPositionIsMeasured.
  def test_row_two_is_level_with_the_sliding_door
    front = Vito.dim(@spec, %w[apertures sliding_door front_edge_x])
    width = Vito.dim(@spec, %w[apertures sliding_door width])
    assert_in_delta front + width, Vito.dim(@spec, %w[seating row2 x_rear]), 1.0
    assert_equal 'measured', @spec.dig('seating', 'row2', 'x_rear', 'confidence')
  end

  # --------------------------------------------------------------- helpers --

  def test_mirror_half_closes_the_loop
    half = [[0, 0], [100, 0], [120, 50], [80, 100], [0, 100]]
    full = Vito.mirror_half(half)

    assert_equal 8, full.length, 'centreline points must not be duplicated'
    assert_equal 2, full.count { |y, _| y.zero? }
    assert_equal [[-80, 100], [-120, 50], [-100, 0]], full[5..]
  end

  def test_mirror_half_handles_degenerate_input
    assert_empty Vito.mirror_half([])
    assert_empty Vito.mirror_half([[0, 0]])
  end

  # Integer inputs must not trip Ruby's integer division.
  def test_half_width_at_interpolates
    half = [[0, 0], [100, 0], [50, 100], [0, 100]]
    assert_in_delta 100.0, Vito.half_width_at(half, 0), 1e-9
    assert_in_delta 75.0, Vito.half_width_at(half, 50), 1e-9
    assert_in_delta 50.0, Vito.half_width_at(half, 100), 1e-9
  end

  def test_half_width_at_finds_the_widest_point_of_the_real_section
    floor_z = Vito.dim(@spec, %w[interior floor_top_z])
    height = Vito.dim(@spec, %w[interior height_max])
    want = Vito.dim(@spec, %w[interior width_max]) / 2

    best = Vito.interior_stations(@spec).flat_map do |_x, sec|
      (0..height.to_i).step(5).map { |dz| Vito.half_width_at(sec, floor_z + dz) }
    end.max
    assert_in_delta want, best, 5.0
  end

  # ------------------------------------------------------------- sections --

  def test_section_at_interpolates_between_stations
    sts = Vito.interior_stations(@spec)
    (xa, la), (xb, lb) = sts[0], sts[1]
    mid = Vito.section_at(@spec, (xa + xb) / 2)

    assert_equal la.length, mid.length
    mid.each_with_index do |(y, _z), i|
      assert_in_delta((la[i][0] + lb[i][0]) / 2.0, y, 1e-9)
    end
  end

  def test_section_at_clamps_outside_the_stations
    sts = Vito.interior_stations(@spec)
    assert_equal sts.first[1], Vito.section_at(@spec, -9999)
    assert_equal sts.last[1], Vito.section_at(@spec, 99_999)
  end

  # Mirrors TestBodyTapersTowardsTheRear in internal/spec.
  def test_body_tapers_towards_the_rear
    z = Vito.dim(@spec, %w[interior floor_top_z]) + 800
    wide = Vito.half_width_at(Vito.section_at(@spec, 2100), z)
    rear = Vito.half_width_at(Vito.section_at(@spec, Vito.dim(@spec, %w[interior rear_inner_x])), z)
    assert_operator rear, :<, wide
    assert_operator wide - rear, :>, 20
  end

  def test_every_station_has_the_same_point_count
    counts = Vito.interior_stations(@spec).map { |_x, loop| loop.length }.uniq
    assert_equal 1, counts.length, 'the loft connects points index to index'
  end

  # ----------------------------------------------------------- arch dome --

  # Mirrors TestArchHeightFallsAwayFromTheApex in internal/spec.
  def test_arch_height_falls_away_from_the_apex
    cx = Vito.dim(@spec, %w[wheel_arches centre_x])
    apex = Vito.dim(@spec, %w[wheel_arches height_above_floor])
    len = Vito.dim(@spec, %w[wheel_arches length])

    assert_in_delta apex, Vito.arch_height_at(@spec, cx), 1.0
    prev = Float::INFINITY
    (0..(len / 2).to_i).step(50) do |dx|
      h = Vito.arch_height_at(@spec, cx + dx)
      assert_operator h, :<=, prev + 1e-9, "arch rises again at dx=#{dx}"
      prev = h
    end
    assert_in_delta 0.0, Vito.arch_height_at(@spec, cx + len), 1e-9
  end

  def test_arch_is_symmetric
    cx = Vito.dim(@spec, %w[wheel_arches centre_x])
    (0..500).step(75) do |dx|
      assert_in_delta Vito.arch_height_at(@spec, cx - dx), Vito.arch_height_at(@spec, cx + dx), 1e-9
    end
  end

  # ----------------------------------------------------------------- seats --

  # Mirrors TestSeatGeometryIsSelfConsistent in internal/spec.
  def test_seat_geometry_is_self_consistent
    %w[row1 row2 row3].each do |key|
      seat = @spec.dig('seating', key)
      lean = Vito.backrest_lean(seat)
      assert_operator lean, :>, 0, "#{key}: backrest should be raked"

      got = Vito.cushion_rear_x(seat) + seat.dig('backrest_thickness', 'value').to_f + lean
      assert_in_delta seat.dig('x_rear', 'value').to_f, got, 1e-6,
                      "#{key}: cushion + thickness + lean must equal x_rear"

      depth = Vito.cushion_rear_x(seat) - seat.dig('x_front', 'value').to_f
      assert_operator depth, :>, 300, "#{key}: cushion depth #{depth} is implausible"
      assert_operator depth, :<, 700, "#{key}: cushion depth #{depth} is implausible"
    end
  end

  # ---------------------------------------------------------- build volume --

  def test_build_volume_profile_respects_the_arch_dome
    floor_z = Vito.dim(@spec, %w[interior floor_top_z])
    hw_clear = Vito.dim(@spec, %w[interior width_between_arches]) / 2
    cx = Vito.dim(@spec, %w[wheel_arches centre_x])

    prof = Vito.build_profile_at(@spec, cx, floor_z)
    arch_top = floor_z + Vito.arch_height_at(@spec, cx)
    prof.each do |y, z|
      next unless z < arch_top - 1e-9

      assert_operator y, :<=, hw_clear + 1e-9, "profile point (#{y}, #{z}) is wider than the arch gap"
    end
  end

  # Mirrors TestBuildVolumeReclaimsWidthBeyondTheArch in internal/model.
  def test_build_volume_reclaims_width_beyond_the_arch
    floor_z = Vito.dim(@spec, %w[interior floor_top_z])
    hw_clear = Vito.dim(@spec, %w[interior width_between_arches]) / 2
    cx = Vito.dim(@spec, %w[wheel_arches centre_x])
    len = Vito.dim(@spec, %w[wheel_arches length])

    prof = Vito.build_profile_at(@spec, cx + len / 2 + 50, floor_z)
    widest_low = prof.select { |_y, z| z < floor_z + 100 }.map(&:first).max
    assert_operator widest_low, :>, hw_clear + 1, 'past the arch the floor width must open back up'
  end

  def test_build_profile_has_a_constant_point_count
    floor_z = Vito.dim(@spec, %w[interior floor_top_z])
    x0 = Vito.dim(@spec, %w[seating row2 x_rear])
    x1 = Vito.dim(@spec, %w[interior rear_inner_x])
    counts = (0..12).map do |i|
      Vito.build_profile_at(@spec, x0 + (x1 - x0) * i / 12.0, floor_z).length
    end.uniq
    assert_equal 1, counts.length, 'a varying point count would break the loft'
  end

  # ------------------------------------------------------------ provenance --

  # Must agree with `go run ./cmd/vito info`.
  def test_confidence_counts_match_go_cli
    counts = Vito.count_confidence(@spec)
    assert_equal 1, counts['measured']
    assert_equal 11, counts['published']
    assert_equal 6, counts['derived']
    assert_equal 32, counts['estimated']
  end

  def test_every_dim_node_has_a_confidence
    missing = []
    walk = lambda do |node, path|
      case node
      when Hash
        if node.key?('value') && !node.key?('confidence')
          missing << path
        else
          node.each { |k, v| walk.call(v, "#{path}.#{k}") }
        end
      when Array
        node.each_with_index { |v, i| walk.call(v, "#{path}[#{i}]") }
      end
    end
    walk.call(@spec, '')
    assert_empty missing, "dimensions without confidence: #{missing.join(', ')}"
  end

  def test_colours_cover_every_style_group
    Vito::STYLE.each_value do |key, _alpha|
      assert Vito::COLOURS.key?(key), "no colour defined for #{key}"
    end
  end
end
